package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"

	extism "github.com/extism/go-sdk"
	"github.com/lyimoexiao/shorturl/internal/model"
)

type runtimeSpec struct {
	plugin     model.Plugin
	manifest   Manifest
	config     map[string]any
	secrets    map[string]string
	wasmPath   string
	createLink func(ctx context.Context, input CreateLinkInput) CreateLinkResult
}

type runtimeInstance struct {
	key    string
	mu     sync.Mutex
	plugin *extism.Plugin
	closed bool
}

type resolvePayload struct {
	OK              bool           `json:"ok"`
	TargetURL       string         `json:"target_url,omitempty"`
	CacheTTLSeconds *int           `json:"cache_ttl_seconds,omitempty"`
	Metadata        map[string]any `json:"metadata,omitempty"`
	ErrorCode       string         `json:"error_code,omitempty"`
	Message         string         `json:"message,omitempty"`
}

type testPayload struct {
	OK    bool       `json:"ok"`
	Steps []TestStep `json:"steps"`
}

type runtimeInput struct {
	TargetConfig map[string]any `json:"target_config,omitempty"`
	Context      map[string]any `json:"context,omitempty"`
}

func newRuntimeInstance(ctx context.Context, spec runtimeSpec) (*runtimeInstance, error) {
	wasmBytes, err := os.ReadFile(spec.wasmPath)
	if err != nil {
		return nil, fmt.Errorf("read plugin module: %w", err)
	}
	effectiveSecrets := spec.secrets
	if !spec.manifest.HasPermission("secrets.read") {
		effectiveSecrets = nil
	}
	combinedConfig := MergeSecrets(spec.manifest.ConfigFields, spec.config, effectiveSecrets)
	extismConfig := StringConfig(spec.manifest.ConfigFields, combinedConfig)
	capability, err := NewHTTPCapability(spec.manifest, spec.config)
	if err != nil {
		return nil, err
	}
	hostFunctions := make([]extism.HostFunction, 0, 2)
	if spec.manifest.HasPermission("http.request") {
		hostFunctions = append(hostFunctions, newHostHTTPFunction(capability))
	}
	if spec.manifest.HasPermission("links.write") && spec.createLink != nil {
		hostFunctions = append(hostFunctions, newHostCreateLinkFunction(spec.createLink))
	}
	maxPages := uint32(spec.manifest.Limits.MemoryMB * 16)
	manifest := extism.Manifest{
		Wasm: []extism.Wasm{
			extism.WasmData{Data: wasmBytes, Hash: spec.manifest.EntrypointSHA256},
		},
		Config:  extismConfig,
		Timeout: spec.manifest.Limits.TimeoutMS,
		Memory: &extism.ManifestMemory{
			MaxPages:             maxPages,
			MaxHttpResponseBytes: spec.manifest.Limits.MaxHTTPResponseBytes,
			MaxVarBytes:          spec.manifest.Limits.MaxVarBytes,
		},
	}
	instance, err := extism.NewPlugin(ctx, manifest, extism.PluginConfig{EnableWasi: true}, hostFunctions)
	if err != nil {
		return nil, fmt.Errorf("load plugin module: %w", err)
	}
	instance.SetLogger(func(extism.LogLevel, string) {})
	return &runtimeInstance{
		key:    runtimeKey(spec.plugin, spec.manifest),
		plugin: instance,
	}, nil
}

func newHostHTTPFunction(capability *HTTPCapability) extism.HostFunction {
	return extism.NewHostFunctionWithStack(
		"shorturl_http",
		func(ctx context.Context, current *extism.CurrentPlugin, stack []uint64) {
			response := HTTPResponse{}
			requestBytes, err := current.ReadBytes(stack[0])
			if err != nil {
				response.Error = "could not read request"
			} else {
				var request HTTPRequest
				if unmarshalErr := json.Unmarshal(requestBytes, &request); unmarshalErr != nil {
					response.Error = "invalid request"
				} else if result, doErr := capability.Do(ctx, request); doErr != nil {
					response.Error = doErr.Error()
				} else {
					response = result
				}
			}
			encoded, _ := json.Marshal(response)
			offset, writeErr := current.WriteBytes(encoded)
			if writeErr != nil {
				stack[0] = 0
				return
			}
			stack[0] = offset
		},
		[]extism.ValueType{extism.ValueTypePTR},
		[]extism.ValueType{extism.ValueTypePTR},
	)
}

func newHostCreateLinkFunction(create func(ctx context.Context, input CreateLinkInput) CreateLinkResult) extism.HostFunction {
	return extism.NewHostFunctionWithStack(
		"shorturl_create_link",
		func(ctx context.Context, current *extism.CurrentPlugin, stack []uint64) {
			result := CreateLinkResult{}
			requestBytes, err := current.ReadBytes(stack[0])
			if err != nil {
				result.ErrorCode = ErrorInvalid
				result.Message = "could not read link request"
			} else {
				var request CreateLinkInput
				if unmarshalErr := json.Unmarshal(requestBytes, &request); unmarshalErr != nil {
					result.ErrorCode = ErrorInvalid
					result.Message = "invalid link request"
				} else {
					result = create(ctx, request)
				}
			}
			encoded, _ := json.Marshal(result)
			offset, writeErr := current.WriteBytes(encoded)
			if writeErr != nil {
				stack[0] = 0
				return
			}
			stack[0] = offset
		},
		[]extism.ValueType{extism.ValueTypePTR},
		[]extism.ValueType{extism.ValueTypePTR},
	)
}

func (r *runtimeInstance) call(ctx context.Context, export string, input any, output any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.plugin == nil {
		return fmt.Errorf("plugin runtime is closed")
	}
	payload, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("encode plugin input: %w", err)
	}
	exitCode, rawOutput, callErr := r.plugin.CallWithContext(ctx, export, payload)
	if callErr != nil {
		return fmt.Errorf("plugin call failed: %w", callErr)
	}
	if exitCode != 0 {
		return fmt.Errorf("plugin returned exit code %d", exitCode)
	}
	if output != nil {
		if err := json.Unmarshal(rawOutput, output); err != nil {
			return fmt.Errorf("decode plugin output: %w", err)
		}
	}
	return nil
}

func (r *runtimeInstance) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.closed = true
	if r.plugin != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = r.plugin.Close(ctx)
		cancel()
		r.plugin = nil
	}
}

func runtimeKey(plugin model.Plugin, manifest Manifest) string {
	return fmt.Sprintf("%s:%s:%d:%s", plugin.ID, plugin.Version, plugin.ConfigRevision, manifest.EntrypointSHA256)
}
