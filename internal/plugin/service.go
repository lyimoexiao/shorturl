package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lyimoexiao/shorturl/internal/cache"
	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/store"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

type Service struct {
	store        *store.Store
	cache        *cache.Cache
	cipher       *SecretCipher
	challengeKey []byte
	pluginDir    string
	runtimeMu    sync.Mutex
	runtimes     map[string]*runtimeInstance
	flight       singleflight.Group
}

func NewService(database *store.Store, linkCache *cache.Cache, dataDir, pluginDir, secretKey string) (*Service, error) {
	cipher, err := LoadSecretCipher(dataDir, secretKey)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(pluginDir) == "" {
		pluginDir = filepath.Join(dataDir, "plugins")
	}
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		return nil, fmt.Errorf("create plugin directory: %w", err)
	}
	return &Service{
		store:        database,
		cache:        linkCache,
		cipher:       cipher,
		challengeKey: deriveChallengeKey(cipher.key),
		pluginDir:    pluginDir,
		runtimes:     make(map[string]*runtimeInstance),
	}, nil
}

func (s *Service) Close() {
	s.runtimeMu.Lock()
	runtimes := s.runtimes
	s.runtimes = make(map[string]*runtimeInstance)
	s.runtimeMu.Unlock()
	for _, entry := range runtimes {
		entry.close()
	}
}

func (s *Service) List() ([]PluginView, error) {
	var records []model.Plugin
	if err := s.store.DB.Order("installed_at ASC").Find(&records).Error; err != nil {
		return nil, fmt.Errorf("load plugins")
	}
	views := make([]PluginView, 0, len(records))
	for _, record := range records {
		view, err := s.viewFor(record)
		if err != nil {
			return nil, err
		}
		views = append(views, view)
	}
	return views, nil
}

func (s *Service) Get(id string) (PluginView, error) {
	record, manifest, nonSecret, secrets, err := s.loadState(id)
	if err != nil {
		return PluginView{}, err
	}
	return toView(record, manifest, nonSecret, secrets), nil
}

func (s *Service) AvailableFor(admin bool) ([]AvailablePluginView, error) {
	var records []model.Plugin
	if err := s.store.DB.Where("enabled = ?", true).Order("installed_at ASC").Find(&records).Error; err != nil {
		return nil, fmt.Errorf("load plugins")
	}
	result := make([]AvailablePluginView, 0, len(records))
	for _, record := range records {
		if !admin && !record.MemberUsable {
			continue
		}
		manifest, err := parseStoredManifest(record)
		if err != nil {
			continue
		}
		if !manifest.HasExtension("target.resolve") && !manifest.HasExtension("rule.evaluate") {
			continue
		}
		result = append(result, AvailablePluginView{
			ID:           record.ID,
			Name:         record.Name,
			Version:      record.Version,
			Description:  record.Description,
			Extensions:   manifest.Extensions,
			TargetFields: manifest.TargetFields,
			RuleFields:   manifest.RuleFields,
		})
	}
	return result, nil
}

func (s *Service) Install(reader io.Reader) (PluginView, error) {
	pkg, err := ParsePackage(reader)
	if err != nil {
		return PluginView{}, newError(ErrorInvalid, err.Error())
	}
	var existing model.Plugin
	if err := s.store.DB.Where("id = ?", pkg.Manifest.ID).First(&existing).Error; err == nil {
		return PluginView{}, newError(ErrorConflict, "plugin is already installed")
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return PluginView{}, newError(ErrorUnavailable, "could not check installed plugins")
	}
	if _, err := writePackage(s.pluginDir, pkg); err != nil {
		return PluginView{}, newError(ErrorUnavailable, "could not store plugin package")
	}
	defaults := ApplyDefaults(pkg.Manifest.ConfigFields, map[string]any{})
	record := model.Plugin{
		ID:             pkg.Manifest.ID,
		Name:           pkg.Manifest.Name,
		Version:        pkg.Manifest.Version,
		APIVersion:     pkg.Manifest.APIVersion,
		Description:    pkg.Manifest.Description,
		ManifestJSON:   string(pkg.ManifestJSON),
		ConfigJSON:     encodeJSON(defaults),
		ConfigRevision: 1,
		Enabled:        false,
		MemberUsable:   false,
		Status:         "disabled",
	}
	if err := s.store.DB.Create(&record).Error; err != nil {
		_ = os.RemoveAll(packageDir(s.pluginDir, record.ID, record.Version, pkg.WasmSHA256))
		return PluginView{}, newError(ErrorConflict, "could not store plugin")
	}
	return toView(record, pkg.Manifest, defaults, map[string]string{}), nil
}

func (s *Service) Upgrade(id string, reader io.Reader) (PluginView, error) {
	oldRecord, oldManifest, oldConfig, oldSecrets, err := s.loadState(id)
	if err != nil {
		return PluginView{}, err
	}
	oldVersion := oldRecord.Version
	oldHash := oldManifest.EntrypointSHA256
	pkg, err := ParsePackage(reader)
	if err != nil {
		return PluginView{}, newError(ErrorInvalid, err.Error())
	}
	if pkg.Manifest.ID != id {
		return PluginView{}, newError(ErrorInvalid, "plugin package id does not match the installed plugin")
	}
	s.invalidateRuntime(id)
	if _, err := writePackage(s.pluginDir, pkg); err != nil {
		return PluginView{}, newError(ErrorUnavailable, "could not store plugin package")
	}
	mergedConfig := ApplyDefaults(pkg.Manifest.ConfigFields, map[string]any{})
	for _, field := range pkg.Manifest.ConfigFields {
		if field.Secret {
			continue
		}
		if value, ok := oldConfig[field.Key]; ok {
			mergedConfig[field.Key] = value
		}
	}
	mergedSecrets := make(map[string]string)
	allowedSecrets := allowedSecretPaths(pkg.Manifest.ConfigFields, mergedConfig)
	for key, value := range oldSecrets {
		if allowedSecrets[key] {
			mergedSecrets[key] = value
		}
	}
	configErr := validateCompleteConfig(pkg.Manifest, mergedConfig, mergedSecrets)
	permissionChanged := permissionFingerprint(oldManifest) != permissionFingerprint(pkg.Manifest)
	enabled := oldRecord.Enabled && configErr == nil && !permissionChanged
	lastError := ""
	if permissionChanged {
		lastError = "plugin permissions or host restrictions changed; review and enable again"
	}
	oldRecord.Name = pkg.Manifest.Name
	oldRecord.Version = pkg.Manifest.Version
	oldRecord.APIVersion = pkg.Manifest.APIVersion
	oldRecord.Description = pkg.Manifest.Description
	oldRecord.ManifestJSON = string(pkg.ManifestJSON)
	oldRecord.ConfigJSON = encodeJSON(mergedConfig)
	oldRecord.ConfigRevision++
	oldRecord.Enabled = enabled
	oldRecord.LastError = lastError
	oldRecord.TestedAt = nil
	oldRecord.Status = statusFor(oldRecord, pkg.Manifest, mergedConfig, mergedSecrets)
	ciphertext, err := s.cipher.Encrypt(mergedSecrets)
	if err != nil {
		return PluginView{}, newError(ErrorUnavailable, "could not encrypt plugin secrets")
	}
	err = s.store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&oldRecord).Error; err != nil {
			return err
		}
		if ciphertext == "" {
			return tx.Where("plugin_id = ?", id).Delete(&model.PluginSecret{}).Error
		}
		secret := model.PluginSecret{PluginID: id, Ciphertext: ciphertext, UpdatedAt: time.Now()}
		return tx.Save(&secret).Error
	})
	if err != nil {
		return PluginView{}, newError(ErrorUnavailable, "could not update plugin")
	}
	if oldVersion != pkg.Manifest.Version || oldHash != pkg.WasmSHA256 {
		_ = os.RemoveAll(packageDir(s.pluginDir, id, oldVersion, oldHash))
	}
	s.invalidateCaches(id)
	return toView(oldRecord, pkg.Manifest, mergedConfig, mergedSecrets), nil
}

func (s *Service) UpdateConfig(id string, input map[string]any, memberUsable *bool, clearSecretFields []string) (PluginView, error) {
	record, manifest, oldConfig, oldSecrets, err := s.loadState(id)
	if err != nil {
		return PluginView{}, err
	}
	fieldMap := make(map[string]Field, len(manifest.ConfigFields))
	for _, field := range manifest.ConfigFields {
		fieldMap[field.Key] = field
	}
	for key := range input {
		if _, ok := fieldMap[key]; !ok {
			return PluginView{}, newError(ErrorInvalid, fmt.Sprintf("unknown config field %q", key))
		}
	}
	clearSet := make(map[string]bool, len(clearSecretFields))
	for _, key := range clearSecretFields {
		if !isSecretPathInManifest(manifest.ConfigFields, key) {
			return PluginView{}, newError(ErrorInvalid, fmt.Sprintf("field %q is not a secret config field", key))
		}
		clearSet[key] = true
	}
	newConfig := ApplyDefaults(manifest.ConfigFields, oldConfig)
	newSecrets := make(map[string]string, len(oldSecrets))
	for key, value := range oldSecrets {
		if isSecretPathInManifest(manifest.ConfigFields, key) {
			newSecrets[key] = value
		}
	}
	for _, field := range manifest.ConfigFields {
		raw, provided := input[field.Key]
		if field.Secret {
			if clearSet[field.Key] {
				delete(newSecrets, field.Key)
				continue
			}
			if !provided || raw == nil {
				continue
			}
			text, ok := raw.(string)
			if !ok {
				return PluginView{}, newError(ErrorInvalid, fmt.Sprintf("%s must be a string", fieldLabel(field)))
			}
			if text != "" {
				newSecrets[field.Key] = text
			}
			continue
		}
		if field.Type == "list" {
			if !provided {
				continue
			}
			if raw == nil {
				delete(newConfig, field.Key)
				for key := range newSecrets {
					if listKey, _, _, ok := splitListSecretPath(key); ok && listKey == field.Key {
						delete(newSecrets, key)
					}
				}
				continue
			}
			items, ok := toListItemMaps(raw)
			if !ok {
				return PluginView{}, newError(ErrorInvalid, fmt.Sprintf("%s must be a list", fieldLabel(field)))
			}
			subFields := make(map[string]Field, len(field.ItemFields))
			for _, sub := range field.ItemFields {
				subFields[sub.Key] = sub
			}
			cleanItems := make([]any, 0, len(items))
			submittedKeys := make(map[string]bool, len(items))
			for index, item := range items {
				for key := range item {
					if _, exists := subFields[key]; !exists {
						return PluginView{}, newError(ErrorInvalid, fmt.Sprintf("%s item %d: unknown field %q", fieldLabel(field), index+1, key))
					}
				}
				rawKey, _ := item[field.ItemKeyField].(string)
				itemKey := strings.TrimSpace(rawKey)
				if itemKey == "" {
					return PluginView{}, newError(ErrorInvalid, fmt.Sprintf("%s item %d: %s is required", fieldLabel(field), index+1, field.ItemKeyField))
				}
				if submittedKeys[itemKey] {
					return PluginView{}, newError(ErrorInvalid, fmt.Sprintf("%s: duplicate item key %q", fieldLabel(field), itemKey))
				}
				submittedKeys[itemKey] = true
				cleanItem := make(map[string]any, len(field.ItemFields))
				for _, sub := range field.ItemFields {
					value, exists := item[sub.Key]
					if sub.Secret {
						path := listSecretPath(field.Key, itemKey, sub.Key)
						if clearSet[path] {
							delete(newSecrets, path)
							continue
						}
						if !exists || value == nil {
							continue
						}
						text, ok := value.(string)
						if !ok {
							return PluginView{}, newError(ErrorInvalid, fmt.Sprintf("%s: %s must be a string", fieldLabel(field), sub.Label))
						}
						if text != "" {
							newSecrets[path] = text
						}
						continue
					}
					if exists {
						cleanItem[sub.Key] = value
					}
				}
				cleanItems = append(cleanItems, cleanItem)
			}
			for key := range newSecrets {
				listKey, itemKey, _, ok := splitListSecretPath(key)
				if !ok || listKey != field.Key {
					continue
				}
				if !submittedKeys[itemKey] {
					delete(newSecrets, key)
				}
			}
			newConfig[field.Key] = cleanItems
			continue
		}
		if provided {
			if raw == nil {
				delete(newConfig, field.Key)
			} else {
				newConfig[field.Key] = raw
			}
		}
	}
	newConfig = ApplyDefaults(manifest.ConfigFields, newConfig)
	for key := range clearSet {
		delete(newSecrets, key)
	}
	if err := validateCompleteConfig(manifest, newConfig, newSecrets); err != nil {
		return PluginView{}, newError(ErrorInvalid, err.Error())
	}
	ciphertext, err := s.cipher.Encrypt(newSecrets)
	if err != nil {
		return PluginView{}, newError(ErrorUnavailable, "could not encrypt plugin secrets")
	}
	record.ConfigJSON = encodeJSON(newConfig)
	record.ConfigRevision++
	record.LastError = ""
	if memberUsable != nil {
		record.MemberUsable = *memberUsable
	}
	record.Status = statusFor(record, manifest, newConfig, newSecrets)
	err = s.store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(&record).Error; err != nil {
			return err
		}
		if ciphertext == "" {
			return tx.Where("plugin_id = ?", id).Delete(&model.PluginSecret{}).Error
		}
		secret := model.PluginSecret{PluginID: id, Ciphertext: ciphertext, UpdatedAt: time.Now()}
		return tx.Save(&secret).Error
	})
	if err != nil {
		return PluginView{}, newError(ErrorUnavailable, "could not save plugin config")
	}
	s.invalidateCaches(id)
	return toView(record, manifest, newConfig, newSecrets), nil
}

func (s *Service) SetEnabled(id string, enabled bool) (PluginView, error) {
	record, manifest, config, secrets, err := s.loadState(id)
	if err != nil {
		return PluginView{}, err
	}
	if enabled {
		if err := validateCompleteConfig(manifest, config, secrets); err != nil {
			return PluginView{}, newError(ErrorNotConfigured, err.Error())
		}
		if _, err := os.Stat(wasmPath(s.pluginDir, record, manifest)); err != nil {
			return PluginView{}, newError(ErrorUnavailable, "plugin module file is missing")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_, err := s.runtimeFor(ctx, record, manifest, config, secrets)
		cancel()
		if err != nil {
			return PluginView{}, newError(ErrorUnavailable, "plugin runtime could not be loaded: "+sanitizeMessage(redactSecrets(err.Error(), secrets)))
		}
		record.Enabled = true
		record.LastError = ""
	} else {
		record.Enabled = false
		s.invalidateRuntime(id)
	}
	record.Status = statusFor(record, manifest, config, secrets)
	if err := s.store.DB.Model(&model.Plugin{}).Where("id = ?", id).Updates(map[string]any{
		"enabled":    record.Enabled,
		"last_error": record.LastError,
		"status":     record.Status,
	}).Error; err != nil {
		return PluginView{}, newError(ErrorUnavailable, "could not update plugin state")
	}
	if !enabled {
		s.invalidateCaches(id)
	}
	return toView(record, manifest, config, secrets), nil
}

func (s *Service) Delete(id string) error {
	record, _, _, _, err := s.loadState(id)
	if err != nil {
		return err
	}
	if record.Enabled {
		return newError(ErrorConflict, "disable plugin before deleting")
	}
	referenced, err := s.pluginReferenced(id)
	if err != nil {
		return newError(ErrorUnavailable, "could not check plugin references")
	}
	if referenced {
		return newError(ErrorConflict, "plugin is still used by one or more links or rules")
	}
	err = s.store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("plugin_id = ?", id).Delete(&model.PluginSecret{}).Error; err != nil {
			return err
		}
		return tx.Where("id = ?", id).Delete(&model.Plugin{}).Error
	})
	if err != nil {
		return newError(ErrorUnavailable, "could not delete plugin")
	}
	s.invalidateCaches(id)
	_ = os.RemoveAll(filepath.Join(s.pluginDir, id))
	return nil
}

func (s *Service) Test(ctx context.Context, id string, targetConfig map[string]any) (TestResult, error) {
	record, manifest, config, secrets, err := s.loadState(id)
	if err != nil {
		return TestResult{}, err
	}
	if err := validateCompleteConfig(manifest, config, secrets); err != nil {
		return TestResult{}, newError(ErrorNotConfigured, err.Error())
	}
	normalizedTarget := map[string]any{}
	if len(targetConfig) > 0 || len(manifest.TargetFields) > 0 {
		if len(targetConfig) > 0 {
			normalizedTarget = ApplyDefaults(manifest.TargetFields, targetConfig)
			if err := ValidateConfigValues(manifest.TargetFields, normalizedTarget, nil); err != nil {
				return TestResult{}, newError(ErrorInvalid, err.Error())
			}
		}
	}
	result := TestResult{Steps: []TestStep{}}
	runtime, runtimeErr := s.runtimeFor(ctx, record, manifest, config, secrets)
	if runtimeErr != nil {
		result.Steps = append(result.Steps, TestStep{Name: "runtime", OK: false, Message: "插件运行时加载失败：" + sanitizeMessage(redactSecrets(runtimeErr.Error(), secrets))})
	} else {
		var payload testPayload
		callErr := runtime.call(ctx, "test_connection", runtimeInput{TargetConfig: normalizedTarget}, &payload)
		if callErr != nil {
			result.Steps = append(result.Steps, TestStep{Name: "runtime", OK: false, Message: sanitizeMessage(redactSecrets(callErr.Error(), secrets))})
		} else {
			result.OK = payload.OK
			if payload.Steps != nil {
				result.Steps = payload.Steps
			}
			for index := range result.Steps {
				result.Steps[index].Name = sanitizeMessage(redactSecrets(result.Steps[index].Name, secrets))
				result.Steps[index].Message = sanitizeMessage(redactSecrets(result.Steps[index].Message, secrets))
			}
			if len(result.Steps) == 0 {
				result.OK = false
				result.Steps = append(result.Steps, TestStep{Name: "runtime", OK: false, Message: "插件未返回测试结果"})
			}
		}
	}
	now := time.Now()
	lastError := ""
	if !result.OK {
		for _, step := range result.Steps {
			if !step.OK {
				lastError = step.Message
				if lastError == "" {
					lastError = step.Name + " failed"
				}
				break
			}
		}
		if lastError == "" {
			lastError = "connection test failed"
		}
	}
	record.TestedAt = &now
	record.LastError = lastError
	record.Status = statusFor(record, manifest, config, secrets)
	_ = s.store.DB.Model(&model.Plugin{}).Where("id = ?", id).Updates(map[string]any{
		"tested_at":  now,
		"last_error": lastError,
		"status":     record.Status,
	}).Error
	result.TestedAt = &now
	return result, nil
}

func (s *Service) ClearCache(id string) (int, error) {
	if _, _, _, _, err := s.loadState(id); err != nil {
		return 0, err
	}
	s.invalidateRuntime(id)
	if s.cache == nil {
		return 0, nil
	}
	return s.cache.DeletePrefix("target:resolve:" + id + ":"), nil
}

func (s *Service) ClearAllCaches() int {
	s.runtimeMu.Lock()
	runtimes := s.runtimes
	s.runtimes = make(map[string]*runtimeInstance)
	s.runtimeMu.Unlock()
	for _, entry := range runtimes {
		entry.close()
	}
	if s.cache == nil {
		return 0
	}
	return s.cache.DeletePrefix("target:resolve:")
}

func (s *Service) ClearResolveCache() int {
	if s.cache == nil {
		return 0
	}
	return s.cache.DeletePrefix("target:resolve:")
}

func (s *Service) ValidateTargetForUser(id string, targetConfig map[string]any, admin bool) (map[string]any, error) {
	record, manifest, _, secrets, err := s.loadState(id)
	if err != nil {
		return nil, err
	}
	if !record.Enabled {
		return nil, newError(ErrorDisabled, "plugin is disabled")
	}
	if !admin && !record.MemberUsable {
		return nil, newError(ErrorForbidden, "plugin is not available to members")
	}
	if err := validateCompleteConfig(manifest, mustConfig(record), secrets); err != nil {
		return nil, newError(ErrorNotConfigured, "plugin configuration is incomplete")
	}
	normalized := ApplyDefaults(manifest.TargetFields, targetConfig)
	if err := ValidateConfigValues(manifest.TargetFields, normalized, nil); err != nil {
		return nil, newError(ErrorInvalid, err.Error())
	}
	if _, err := os.Stat(wasmPath(s.pluginDir, record, manifest)); err != nil {
		return nil, newError(ErrorUnavailable, "plugin module file is missing")
	}
	return normalized, nil
}

func (s *Service) ValidateRuleForUser(id string, ruleConfig map[string]any, admin bool) (map[string]any, error) {
	record, manifest, _, secrets, err := s.loadState(id)
	if err != nil {
		return nil, err
	}
	if !record.Enabled {
		return nil, newError(ErrorDisabled, "plugin is disabled")
	}
	if !admin && !record.MemberUsable {
		return nil, newError(ErrorForbidden, "plugin is not available to members")
	}
	if !manifest.HasExtension("rule.evaluate") {
		return nil, newError(ErrorNotFound, "plugin does not support rule evaluation")
	}
	if err := validateCompleteConfig(manifest, mustConfig(record), secrets); err != nil {
		return nil, newError(ErrorNotConfigured, "plugin configuration is incomplete")
	}
	normalized := ApplyDefaults(manifest.RuleFields, ruleConfig)
	if err := ValidateConfigValues(manifest.RuleFields, normalized, nil); err != nil {
		return nil, newError(ErrorInvalid, err.Error())
	}
	if _, err := os.Stat(wasmPath(s.pluginDir, record, manifest)); err != nil {
		return nil, newError(ErrorUnavailable, "plugin module file is missing")
	}
	return normalized, nil
}

func (s *Service) ResolveTarget(ctx context.Context, id string, targetConfig map[string]any, linkContext map[string]any) (Resolution, error) {
	record, manifest, config, secrets, err := s.loadState(id)
	if err != nil {
		return Resolution{}, err
	}
	if !record.Enabled {
		return Resolution{}, newError(ErrorDisabled, "plugin is disabled")
	}
	normalizedTarget := ApplyDefaults(manifest.TargetFields, targetConfig)
	if err := ValidateConfigValues(manifest.TargetFields, normalizedTarget, nil); err != nil {
		return Resolution{}, newError(ErrorInvalid, err.Error())
	}
	if err := validateCompleteConfig(manifest, config, secrets); err != nil {
		return Resolution{}, newError(ErrorNotConfigured, "plugin configuration is incomplete")
	}
	effectiveContext := runtimeContext(manifest, linkContext)
	hashInput := map[string]any{"target": normalizedTarget}
	if len(effectiveContext) > 0 {
		hashInput["context"] = effectiveContext
	}
	encoded, _ := json.Marshal(hashInput)
	sum := sha256.Sum256(encoded)
	key := fmt.Sprintf("target:resolve:%s:%s:%d:%s", record.ID, record.Version, record.ConfigRevision, hex.EncodeToString(sum[:]))
	if s.cache != nil {
		if value, ok := s.cache.Get(key); ok {
			if resolution, ok := value.(Resolution); ok {
				return resolution, nil
			}
		}
	}
	value, err, _ := s.flight.Do(key, func() (any, error) {
		if s.cache != nil {
			if cached, ok := s.cache.Get(key); ok {
				if resolution, ok := cached.(Resolution); ok {
					return resolution, nil
				}
			}
		}
		resolution, resolveErr := s.resolveUncached(ctx, record, manifest, config, secrets, normalizedTarget, effectiveContext)
		if resolveErr != nil {
			return nil, resolveErr
		}
		if s.cache != nil && resolution.CacheTTLSeconds > 0 {
			s.cache.SetTTL(key, resolution, time.Duration(resolution.CacheTTLSeconds)*time.Second)
		}
		return resolution, nil
	})
	if err != nil {
		return Resolution{}, err
	}
	resolution, ok := value.(Resolution)
	if !ok {
		return Resolution{}, newError(ErrorUnavailable, "invalid plugin resolution result")
	}
	return resolution, nil
}

func (s *Service) resolveUncached(ctx context.Context, record model.Plugin, manifest Manifest, config map[string]any, secrets map[string]string, targetConfig, linkContext map[string]any) (Resolution, error) {
	runtime, err := s.runtimeFor(ctx, record, manifest, config, secrets)
	if err != nil {
		return Resolution{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(err.Error(), secrets)))
	}
	input := runtimeInput{TargetConfig: targetConfig}
	if len(linkContext) > 0 {
		input.Context = linkContext
	}
	var payload resolvePayload
	if err := runtime.call(ctx, "target_resolve", input, &payload); err != nil {
		return Resolution{}, newError(ErrorUnavailable, sanitizeMessage(redactSecrets(err.Error(), secrets)))
	}
	if !payload.OK {
		code := payload.ErrorCode
		if code == "" {
			code = ErrorUnavailable
		}
		return Resolution{}, newError(code, sanitizeMessage(redactSecrets(payload.Message, secrets)))
	}
	targetURL, err := ValidateResolvedURL(payload.TargetURL)
	if err != nil {
		return Resolution{}, newError(ErrorUnavailable, "plugin returned an invalid target URL")
	}
	ttl := 60
	if payload.CacheTTLSeconds != nil {
		ttl = *payload.CacheTTLSeconds
	}
	if ttl < 0 {
		ttl = 0
	}
	if ttl > 3600 {
		ttl = 3600
	}
	return Resolution{
		TargetURL:       targetURL,
		CacheTTLSeconds: ttl,
		Metadata:        payload.Metadata,
	}, nil
}

func runtimeContext(manifest Manifest, linkContext map[string]any) map[string]any {
	if !manifest.HasPermission("request.read") || len(linkContext) == 0 {
		return nil
	}
	return linkContext
}

func (s *Service) runtimeFor(ctx context.Context, record model.Plugin, manifest Manifest, config map[string]any, secrets map[string]string) (*runtimeInstance, error) {
	key := runtimeKey(record, manifest)
	s.runtimeMu.Lock()
	if entry := s.runtimes[record.ID]; entry != nil && entry.key == key {
		s.runtimeMu.Unlock()
		return entry, nil
	}
	s.runtimeMu.Unlock()
	spec := runtimeSpec{
		plugin:     record,
		manifest:   manifest,
		config:     config,
		secrets:    secrets,
		wasmPath:   wasmPath(s.pluginDir, record, manifest),
		createLink: s.createLinkHandler(record.ID),
	}
	entry, err := newRuntimeInstance(ctx, spec)
	if err != nil {
		return nil, err
	}
	s.runtimeMu.Lock()
	if current := s.runtimes[record.ID]; current != nil && current.key == key {
		s.runtimeMu.Unlock()
		entry.close()
		return current, nil
	}
	previous := s.runtimes[record.ID]
	s.runtimes[record.ID] = entry
	s.runtimeMu.Unlock()
	if previous != nil {
		previous.close()
	}
	return entry, nil
}

func (s *Service) invalidateRuntime(id string) {
	s.runtimeMu.Lock()
	entry := s.runtimes[id]
	delete(s.runtimes, id)
	s.runtimeMu.Unlock()
	if entry != nil {
		entry.close()
	}
}

func (s *Service) invalidateCaches(id string) {
	s.invalidateRuntime(id)
	if s.cache != nil {
		s.cache.DeletePrefix("target:resolve:" + id + ":")
	}
}

func (s *Service) loadState(id string) (model.Plugin, Manifest, map[string]any, map[string]string, error) {
	var record model.Plugin
	if err := s.store.DB.Where("id = ?", id).First(&record).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return model.Plugin{}, Manifest{}, nil, nil, newError(ErrorNotFound, "plugin not found")
		}
		return model.Plugin{}, Manifest{}, nil, nil, newError(ErrorUnavailable, "could not load plugin")
	}
	manifest, err := parseStoredManifest(record)
	if err != nil {
		return model.Plugin{}, Manifest{}, nil, nil, newError(ErrorUnavailable, "stored plugin manifest is invalid")
	}
	config := decodeConfig(record.ConfigJSON)
	secrets, err := s.loadSecrets(id)
	if err != nil {
		return model.Plugin{}, Manifest{}, nil, nil, newError(ErrorUnavailable, "could not decrypt plugin secrets")
	}
	return record, manifest, config, secrets, nil
}

func (s *Service) viewFor(record model.Plugin) (PluginView, error) {
	manifest, err := parseStoredManifest(record)
	if err != nil {
		return PluginView{}, newError(ErrorUnavailable, "stored plugin manifest is invalid")
	}
	secrets, err := s.loadSecrets(record.ID)
	if err != nil {
		return PluginView{}, newError(ErrorUnavailable, "could not decrypt plugin secrets")
	}
	return toView(record, manifest, decodeConfig(record.ConfigJSON), secrets), nil
}

func (s *Service) loadSecrets(id string) (map[string]string, error) {
	var record model.PluginSecret
	if err := s.store.DB.Where("plugin_id = ?", id).First(&record).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	return s.cipher.Decrypt(record.Ciphertext)
}

func (s *Service) pluginReferenced(id string) (bool, error) {
	var links []model.Link
	if err := s.store.DB.Select("id", "targets_json", "rules_json").Find(&links).Error; err != nil {
		return false, err
	}
	for _, link := range links {
		var targets []model.RedirectTarget
		if err := json.Unmarshal([]byte(link.TargetsJSON), &targets); err == nil {
			for _, target := range targets {
				if target.Type == "plugin" && target.PluginID == id {
					return true, nil
				}
			}
		}
		var rules []model.Rule
		if err := json.Unmarshal([]byte(link.RulesJSON), &rules); err == nil {
			for _, rule := range rules {
				if strings.EqualFold(rule.Type, "plugin") && rule.PluginID == id {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func parseStoredManifest(record model.Plugin) (Manifest, error) {
	var manifest Manifest
	if err := json.Unmarshal([]byte(record.ManifestJSON), &manifest); err != nil {
		return Manifest{}, err
	}
	if err := NormalizeManifest(&manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func decodeConfig(value string) map[string]any {
	result := map[string]any{}
	if value == "" {
		return result
	}
	_ = json.Unmarshal([]byte(value), &result)
	if result == nil {
		result = map[string]any{}
	}
	return result
}

func encodeJSON(value any) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func toView(record model.Plugin, manifest Manifest, config map[string]any, secrets map[string]string) PluginView {
	if config == nil {
		config = map[string]any{}
	}
	secretConfigured := secretConfiguredMap(manifest.ConfigFields, config, secrets)
	return PluginView{
		ID:                       record.ID,
		Name:                     record.Name,
		Version:                  record.Version,
		APIVersion:               record.APIVersion,
		Description:              record.Description,
		Runtime:                  manifest.Runtime,
		Extensions:               manifest.Extensions,
		Permissions:              manifest.Permissions,
		AllowedHostFields:        manifest.AllowedHostFields,
		AllowPrivateNetworkField: manifest.AllowPrivateNetworkField,
		ConfigFields:             manifest.ConfigFields,
		TargetFields:             manifest.TargetFields,
		RuleFields:               manifest.RuleFields,
		SecretFields:             manifest.SecretFields,
		SecretConfigured:         secretConfigured,
		Limits:                   manifest.Limits,
		Config:                   config,
		MemberUsable:             record.MemberUsable,
		Enabled:                  record.Enabled,
		Status:                   statusFor(record, manifest, config, secrets),
		LastError:                record.LastError,
		TestedAt:                 record.TestedAt,
		InstalledAt:              record.InstalledAt,
		UpdatedAt:                record.UpdatedAt,
		ConfigRevision:           record.ConfigRevision,
	}
}

func statusFor(record model.Plugin, manifest Manifest, config map[string]any, secrets map[string]string) string {
	if !record.Enabled {
		return "disabled"
	}
	if err := validateCompleteConfig(manifest, config, secrets); err != nil {
		return "unconfigured"
	}
	if strings.TrimSpace(record.LastError) != "" {
		return "error"
	}
	return "ready"
}

func validateCompleteConfig(manifest Manifest, config map[string]any, secrets map[string]string) error {
	combined := MergeSecrets(manifest.ConfigFields, config, secrets)
	return ValidateConfigValues(manifest.ConfigFields, combined, nil)
}

func isSecretPathInManifest(fields []Field, path string) bool {
	if !strings.Contains(path, ".") {
		for _, field := range fields {
			if field.Key == path {
				return field.Secret
			}
		}
		return false
	}
	listKey, _, subKey, ok := splitListSecretPath(path)
	if !ok {
		return false
	}
	for _, field := range fields {
		if field.Key != listKey || field.Type != "list" {
			continue
		}
		for _, sub := range field.ItemFields {
			if sub.Key == subKey {
				return sub.Secret
			}
		}
	}
	return false
}

func mustConfig(record model.Plugin) map[string]any {
	return decodeConfig(record.ConfigJSON)
}

func permissionFingerprint(manifest Manifest) string {
	payload := struct {
		Permissions              []string `json:"permissions"`
		AllowedHosts             []string `json:"allowed_hosts"`
		AllowedHostFields        []string `json:"allowed_host_fields"`
		AllowPrivateNetworkField string   `json:"allow_private_network_field"`
		SecretFields             []string `json:"secret_fields"`
	}{
		Permissions:              manifest.Permissions,
		AllowedHosts:             manifest.AllowedHosts,
		AllowedHostFields:        manifest.AllowedHostFields,
		AllowPrivateNetworkField: manifest.AllowPrivateNetworkField,
		SecretFields:             manifest.SecretFields,
	}
	return encodeJSON(payload)
}

func packageDir(pluginDir, id, version, hash string) string {
	shortHash := hash
	if len(shortHash) > 12 {
		shortHash = shortHash[:12]
	}
	return filepath.Join(pluginDir, id, version+"-"+shortHash)
}

func wasmPath(pluginDir string, record model.Plugin, manifest Manifest) string {
	return filepath.Join(packageDir(pluginDir, record.ID, record.Version, manifest.EntrypointSHA256), manifest.Entrypoint)
}

func writePackage(pluginDir string, pkg *PluginPackage) (string, error) {
	dir := packageDir(pluginDir, pkg.Manifest.ID, pkg.Manifest.Version, pkg.WasmSHA256)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := writeFileAtomic(filepath.Join(dir, "manifest.json"), pkg.ManifestJSON); err != nil {
		return "", err
	}
	if err := writeFileAtomic(filepath.Join(dir, pkg.Manifest.Entrypoint), pkg.WasmBytes); err != nil {
		return "", err
	}
	return dir, nil
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tempPath := file.Name()
	defer func() {
		_ = os.Remove(tempPath)
	}()
	if err := file.Chmod(0o644); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}
