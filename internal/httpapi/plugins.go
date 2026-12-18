package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/lyimoexiao/shorturl/internal/plugin"
)

const maxPluginUploadBytes = (32 << 20) + (1 << 20)

type pluginConfigRequest struct {
	Config            map[string]any `json:"config"`
	MemberUsable      *bool          `json:"member_usable,omitempty"`
	ClearSecretFields []string       `json:"clear_secret_fields,omitempty"`
}

type pluginTestRequest struct {
	TargetConfig map[string]any `json:"target_config,omitempty"`
}

func (s *Server) listPlugins(w http.ResponseWriter, r *http.Request) {
	if !isAdmin(currentUser(r)) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	if !s.pluginServiceAvailable(w) {
		return
	}
	plugins, err := s.plugins.List()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load plugins")
		return
	}
	writeJSON(w, http.StatusOK, plugins)
}

func (s *Server) availablePlugins(w http.ResponseWriter, r *http.Request) {
	if !s.pluginServiceAvailable(w) {
		return
	}
	plugins, err := s.plugins.AvailableFor(isAdmin(currentUser(r)))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load available plugins")
		return
	}
	writeJSON(w, http.StatusOK, plugins)
}

func (s *Server) installPlugin(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	if !isAdmin(current) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	if !s.pluginServiceAvailable(w) {
		return
	}
	file, cleanup, ok := readPluginPackage(w, r)
	if !ok {
		return
	}
	defer cleanup()
	defer file.Close()

	view, err := s.plugins.Install(file)
	if err != nil {
		writePluginError(w, err)
		return
	}
	s.audit(&current.ID, "install", "plugin", view.ID, s.clientIP(r), map[string]any{
		"name":        view.Name,
		"version":     view.Version,
		"permissions": view.Permissions,
	})
	writeJSON(w, http.StatusCreated, view)
}

func (s *Server) upgradePlugin(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	if !isAdmin(current) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	if !s.pluginServiceAvailable(w) {
		return
	}
	id := chi.URLParam(r, "id")
	oldView, oldErr := s.plugins.Get(id)

	file, cleanup, ok := readPluginPackage(w, r)
	if !ok {
		return
	}
	defer cleanup()
	defer file.Close()

	view, err := s.plugins.Upgrade(id, file)
	if err != nil {
		writePluginError(w, err)
		return
	}
	s.resolver.ResetAll()
	detail := map[string]any{
		"name":        view.Name,
		"version":     view.Version,
		"enabled":     view.Enabled,
		"permissions": view.Permissions,
	}
	if oldErr == nil {
		detail["previous_version"] = oldView.Version
		detail["previous_permissions"] = oldView.Permissions
		detail["permissions_changed"] = !sameStrings(oldView.Permissions, view.Permissions)
	}
	s.audit(&current.ID, "upgrade", "plugin", id, s.clientIP(r), detail)
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) updatePluginConfig(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	if !isAdmin(current) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	if !s.pluginServiceAvailable(w) {
		return
	}
	id := chi.URLParam(r, "id")
	var input pluginConfigRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	view, err := s.plugins.UpdateConfig(id, input.Config, input.MemberUsable, input.ClearSecretFields)
	if err != nil {
		writePluginError(w, err)
		return
	}
	s.resolver.ResetAll()
	changedFields := make([]string, 0, len(input.Config)+len(input.ClearSecretFields))
	for key := range input.Config {
		changedFields = append(changedFields, key)
	}
	changedFields = append(changedFields, input.ClearSecretFields...)
	changedFields = uniqueSortedStrings(changedFields)
	s.audit(&current.ID, "update", "plugin", id, s.clientIP(r), map[string]any{
		"changed_fields": changedFields,
		"member_usable":  view.MemberUsable,
	})
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) enablePlugin(w http.ResponseWriter, r *http.Request) {
	s.setPluginEnabled(w, r, true)
}

func (s *Server) disablePlugin(w http.ResponseWriter, r *http.Request) {
	s.setPluginEnabled(w, r, false)
}

func (s *Server) setPluginEnabled(w http.ResponseWriter, r *http.Request, enabled bool) {
	current := currentUser(r)
	if !isAdmin(current) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	if !s.pluginServiceAvailable(w) {
		return
	}
	id := chi.URLParam(r, "id")
	view, err := s.plugins.SetEnabled(id, enabled)
	if err != nil {
		writePluginError(w, err)
		return
	}
	s.resolver.ResetAll()
	action := "disable"
	if enabled {
		action = "enable"
	}
	s.audit(&current.ID, action, "plugin", id, s.clientIP(r), map[string]any{
		"name":        view.Name,
		"version":     view.Version,
		"permissions": view.Permissions,
	})
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) testPlugin(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	if !isAdmin(current) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	if !s.pluginServiceAvailable(w) {
		return
	}
	id := chi.URLParam(r, "id")
	var input pluginTestRequest
	if !decodeOptionalJSON(w, r, &input) {
		return
	}
	result, err := s.plugins.Test(r.Context(), id, input.TargetConfig)
	if err != nil {
		writePluginError(w, err)
		return
	}
	steps := make([]map[string]any, 0, len(result.Steps))
	for _, step := range result.Steps {
		steps = append(steps, map[string]any{
			"name":        step.Name,
			"ok":          step.OK,
			"message":     step.Message,
			"duration_ms": step.DurationMS,
		})
	}
	s.audit(&current.ID, "test", "plugin", id, s.clientIP(r), map[string]any{
		"ok":    result.OK,
		"steps": steps,
	})
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) clearPluginCache(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	if !isAdmin(current) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	if !s.pluginServiceAvailable(w) {
		return
	}
	id := chi.URLParam(r, "id")
	cleared, err := s.plugins.ClearCache(id)
	if err != nil {
		writePluginError(w, err)
		return
	}
	s.resolver.ResetAll()
	s.audit(&current.ID, "clear_cache", "plugin", id, s.clientIP(r), map[string]any{"entries": cleared})
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "cleared": cleared})
}

func (s *Server) deletePlugin(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	if !isAdmin(current) {
		writeError(w, http.StatusForbidden, "admin role required")
		return
	}
	if !s.pluginServiceAvailable(w) {
		return
	}
	id := chi.URLParam(r, "id")
	view, _ := s.plugins.Get(id)
	if err := s.plugins.Delete(id); err != nil {
		writePluginError(w, err)
		return
	}
	s.resolver.ResetAll()
	detail := map[string]any{}
	if view.ID != "" {
		detail["name"] = view.Name
		detail["version"] = view.Version
	}
	s.audit(&current.ID, "delete", "plugin", id, s.clientIP(r), detail)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) pluginServiceAvailable(w http.ResponseWriter) bool {
	if s.plugins == nil {
		writeError(w, http.StatusServiceUnavailable, "plugin service is unavailable")
		return false
	}
	return true
}

func readPluginPackage(w http.ResponseWriter, r *http.Request) (multipartFile, func(), bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPluginUploadBytes)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid plugin package upload")
		return nil, func() {}, false
	}
	cleanup := func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}
	file, _, err := r.FormFile("package")
	if err != nil {
		cleanup()
		writeError(w, http.StatusBadRequest, "plugin package file is required")
		return nil, func() {}, false
	}
	return file, cleanup, true
}

type multipartFile interface {
	io.Reader
	io.Closer
}

func decodeOptionalJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return true
	}
	if err := json.Unmarshal(body, target); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return false
	}
	return true
}

func writePluginError(w http.ResponseWriter, err error) {
	var pluginErr *plugin.Error
	if !errors.As(err, &pluginErr) {
		writeError(w, http.StatusInternalServerError, "plugin operation failed")
		return
	}
	status := http.StatusBadRequest
	switch pluginErr.Code {
	case plugin.ErrorForbidden:
		status = http.StatusForbidden
	case plugin.ErrorNotFound:
		status = http.StatusNotFound
	case plugin.ErrorConflict, plugin.ErrorDisabled:
		status = http.StatusConflict
	case plugin.ErrorUnavailable:
		status = http.StatusServiceUnavailable
	case plugin.ErrorNotConfigured, plugin.ErrorInvalid:
		status = http.StatusBadRequest
	}
	writeError(w, status, pluginErr.Message)
}

func uniqueSortedStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func sameStrings(left, right []string) bool {
	leftCopy := append([]string(nil), left...)
	rightCopy := append([]string(nil), right...)
	sort.Strings(leftCopy)
	sort.Strings(rightCopy)
	if len(leftCopy) != len(rightCopy) {
		return false
	}
	for index := range leftCopy {
		if leftCopy[index] != rightCopy[index] {
			return false
		}
	}
	return true
}
