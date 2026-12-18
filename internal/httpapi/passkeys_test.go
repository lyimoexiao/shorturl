package httpapi

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
	"github.com/go-chi/chi/v5"
	"github.com/lyimoexiao/shorturl/internal/model"
	"github.com/lyimoexiao/shorturl/internal/settings"
)

const (
	testPasskeyOrigin = "https://short.example.com"
	testPasskeyHost   = "short.example.com"
)

type passkeyOptionsTestResponse struct {
	ChallengeID string `json:"challenge_id"`
	Options     struct {
		PublicKey struct {
			Challenge string `json:"challenge"`
			RP        struct {
				ID string `json:"id"`
			} `json:"rp"`
			User struct {
				ID string `json:"id"`
			} `json:"user"`
			AuthenticatorSelection struct {
				ResidentKey      string `json:"residentKey"`
				UserVerification string `json:"userVerification"`
			} `json:"authenticatorSelection"`
		} `json:"publicKey"`
	} `json:"options"`
}

type virtualPasskey struct {
	t            *testing.T
	rpID         string
	origin       string
	key          *ecdsa.PrivateKey
	credentialID []byte
	signCount    uint32
}

func newVirtualPasskey(t *testing.T, rpID, origin string) *virtualPasskey {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate passkey key: %v", err)
	}
	credentialID := make([]byte, 16)
	if _, err := rand.Read(credentialID); err != nil {
		t.Fatalf("generate credential id: %v", err)
	}
	return &virtualPasskey{t: t, rpID: rpID, origin: origin, key: key, credentialID: credentialID}
}

func (a *virtualPasskey) registrationResponse(challenge string, userHandle []byte) json.RawMessage {
	a.t.Helper()
	clientData, err := json.Marshal(map[string]any{
		"type":        "webauthn.create",
		"challenge":   challenge,
		"origin":      a.origin,
		"crossOrigin": false,
	})
	if err != nil {
		a.t.Fatalf("marshal client data: %v", err)
	}
	rpHash := sha256.Sum256([]byte(a.rpID))
	authData := make([]byte, 0, 160)
	authData = append(authData, rpHash[:]...)
	authData = append(authData, 0x45)
	authData = append(authData, 0, 0, 0, 0)
	authData = append(authData, make([]byte, 16)...)
	credentialIDLength := make([]byte, 2)
	binary.BigEndian.PutUint16(credentialIDLength, uint16(len(a.credentialID)))
	authData = append(authData, credentialIDLength...)
	authData = append(authData, a.credentialID...)
	x := make([]byte, 32)
	y := make([]byte, 32)
	a.key.PublicKey.X.FillBytes(x)
	a.key.PublicKey.Y.FillBytes(y)
	coseKey, err := cbor.Marshal(map[int]any{1: 2, 3: -7, -1: 1, -2: x, -3: y})
	if err != nil {
		a.t.Fatalf("marshal cose key: %v", err)
	}
	authData = append(authData, coseKey...)
	attestationObject, err := cbor.Marshal(map[string]any{
		"fmt":      "none",
		"attStmt":  map[string]any{},
		"authData": authData,
	})
	if err != nil {
		a.t.Fatalf("marshal attestation object: %v", err)
	}
	credentialID := base64.RawURLEncoding.EncodeToString(a.credentialID)
	payload, err := json.Marshal(map[string]any{
		"id":                      credentialID,
		"rawId":                   credentialID,
		"type":                    "public-key",
		"authenticatorAttachment": "platform",
		"clientExtensionResults":  map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"attestationObject": base64.RawURLEncoding.EncodeToString(attestationObject),
			"transports":        []string{"internal"},
		},
	})
	if err != nil {
		a.t.Fatalf("marshal registration response: %v", err)
	}
	return payload
}

func (a *virtualPasskey) assertionResponse(challenge string, userHandle []byte) json.RawMessage {
	a.t.Helper()
	clientData, err := json.Marshal(map[string]any{
		"type":        "webauthn.get",
		"challenge":   challenge,
		"origin":      a.origin,
		"crossOrigin": false,
	})
	if err != nil {
		a.t.Fatalf("marshal client data: %v", err)
	}
	a.signCount++
	rpHash := sha256.Sum256([]byte(a.rpID))
	authData := make([]byte, 0, 64)
	authData = append(authData, rpHash[:]...)
	authData = append(authData, 0x05)
	counter := make([]byte, 4)
	binary.BigEndian.PutUint32(counter, a.signCount)
	authData = append(authData, counter...)
	clientDataHash := sha256.Sum256(clientData)
	signed := append(append([]byte{}, authData...), clientDataHash[:]...)
	digest := sha256.Sum256(signed)
	signature, err := ecdsa.SignASN1(rand.Reader, a.key, digest[:])
	if err != nil {
		a.t.Fatalf("sign assertion: %v", err)
	}
	credentialID := base64.RawURLEncoding.EncodeToString(a.credentialID)
	payload, err := json.Marshal(map[string]any{
		"id":                      credentialID,
		"rawId":                   credentialID,
		"type":                    "public-key",
		"authenticatorAttachment": "platform",
		"clientExtensionResults":  map[string]any{},
		"response": map[string]any{
			"clientDataJSON":    base64.RawURLEncoding.EncodeToString(clientData),
			"authenticatorData": base64.RawURLEncoding.EncodeToString(authData),
			"signature":         base64.RawURLEncoding.EncodeToString(signature),
			"userHandle":        base64.RawURLEncoding.EncodeToString(userHandle),
		},
	})
	if err != nil {
		a.t.Fatalf("marshal assertion response: %v", err)
	}
	return payload
}

func passkeyHTTPRequest(method, path, origin string, body any, user *model.User) *http.Request {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			panic(err)
		}
		reader = bytes.NewReader(raw)
	}
	request := httptest.NewRequest(method, "https://"+testPasskeyHost+path, reader)
	request.Header.Set("Content-Type", "application/json")
	if origin != "" {
		request.Header.Set("Origin", origin)
	}
	if user != nil {
		request = request.WithContext(contextWithUser(request, *user))
	}
	return request
}

func registerPasskeyForTest(t *testing.T, server *Server, user model.User, passkey *virtualPasskey, name string) *httptest.ResponseRecorder {
	t.Helper()
	optionsRecorder := serveHandler(t, server.passkeyRegisterOptions, passkeyHTTPRequest(http.MethodPost, "/api/auth/passkeys/register/options", testPasskeyOrigin, nil, &user))
	if optionsRecorder.Code != http.StatusOK {
		t.Fatalf("register options status %d: %s", optionsRecorder.Code, optionsRecorder.Body.String())
	}
	options := decodeResponse[passkeyOptionsTestResponse](t, optionsRecorder)
	userHandle, err := base64.RawURLEncoding.DecodeString(options.Options.PublicKey.User.ID)
	if err != nil {
		t.Fatalf("decode user handle: %v", err)
	}
	response := passkey.registrationResponse(options.Options.PublicKey.Challenge, userHandle)
	verifyRequest := passkeyHTTPRequest(http.MethodPost, "/api/auth/passkeys/register/verify?challenge_id="+options.ChallengeID, testPasskeyOrigin, map[string]any{
		"name":       name,
		"credential": response,
	}, &user)
	return serveHandler(t, server.passkeyRegisterVerify, verifyRequest)
}

func TestPasskeyRegistrationLoginAndCascade(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	alice := createTestUser(t, server.store.DB, "alice", "member")
	other := createTestUser(t, server.store.DB, "other", "member")

	optionsRecorder := serveHandler(t, server.passkeyRegisterOptions, passkeyHTTPRequest(http.MethodPost, "/api/auth/passkeys/register/options", testPasskeyOrigin, nil, &alice))
	if optionsRecorder.Code != http.StatusOK {
		t.Fatalf("register options status %d: %s", optionsRecorder.Code, optionsRecorder.Body.String())
	}
	options := decodeResponse[passkeyOptionsTestResponse](t, optionsRecorder)
	if options.Options.PublicKey.RP.ID != testPasskeyHost {
		t.Fatalf("unexpected rp id: %+v", options.Options.PublicKey.RP)
	}
	if options.Options.PublicKey.AuthenticatorSelection.ResidentKey != "required" || options.Options.PublicKey.AuthenticatorSelection.UserVerification != "required" {
		t.Fatalf("unexpected authenticator selection: %+v", options.Options.PublicKey.AuthenticatorSelection)
	}
	userHandle, err := base64.RawURLEncoding.DecodeString(options.Options.PublicKey.User.ID)
	if err != nil {
		t.Fatalf("decode user handle: %v", err)
	}
	passkey := newVirtualPasskey(t, testPasskeyHost, testPasskeyOrigin)
	verifyRequest := passkeyHTTPRequest(http.MethodPost, "/api/auth/passkeys/register/verify?challenge_id="+options.ChallengeID, testPasskeyOrigin, map[string]any{
		"name":       "MacBook Touch ID",
		"credential": passkey.registrationResponse(options.Options.PublicKey.Challenge, userHandle),
	}, &alice)
	verifyRecorder := serveHandler(t, server.passkeyRegisterVerify, verifyRequest)
	if verifyRecorder.Code != http.StatusCreated {
		t.Fatalf("register verify status %d: %s", verifyRecorder.Code, verifyRecorder.Body.String())
	}
	var created passkeyView
	if err := json.Unmarshal(verifyRecorder.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created passkey: %v", err)
	}
	if created.ID == 0 || created.Name != "MacBook Touch ID" {
		t.Fatalf("unexpected created passkey: %+v", created)
	}
	var credentialRow model.PasskeyCredential
	if err := server.store.DB.First(&credentialRow, created.ID).Error; err != nil {
		t.Fatalf("load credential: %v", err)
	}
	if credentialRow.UserID != alice.ID || credentialRow.SignCount != 0 {
		t.Fatalf("unexpected credential row: %+v", credentialRow)
	}

	listRecorder := serveHandler(t, server.listPasskeys, passkeyHTTPRequest(http.MethodGet, "/api/auth/passkeys", testPasskeyOrigin, nil, &alice))
	if listRecorder.Code != http.StatusOK {
		t.Fatalf("list passkeys status %d: %s", listRecorder.Code, listRecorder.Body.String())
	}
	var listed []passkeyView
	if err := json.Unmarshal(listRecorder.Body.Bytes(), &listed); err != nil || len(listed) != 1 {
		t.Fatalf("unexpected passkey list %q: %v", listRecorder.Body.String(), err)
	}

	loginOptionsRecorder := serveHandler(t, server.passkeyLoginOptions, passkeyHTTPRequest(http.MethodPost, "/api/auth/passkey/login/options", testPasskeyOrigin, nil, nil))
	if loginOptionsRecorder.Code != http.StatusOK {
		t.Fatalf("login options status %d: %s", loginOptionsRecorder.Code, loginOptionsRecorder.Body.String())
	}
	loginOptions := decodeResponse[passkeyOptionsTestResponse](t, loginOptionsRecorder)
	loginRequest := passkeyHTTPRequest(http.MethodPost, "/api/auth/passkey/login/verify?challenge_id="+loginOptions.ChallengeID, testPasskeyOrigin, json.RawMessage(passkey.assertionResponse(loginOptions.Options.PublicKey.Challenge, userHandle)), nil)
	loginRecorder := serveHandler(t, server.passkeyLoginVerify, loginRequest)
	if loginRecorder.Code != http.StatusOK {
		t.Fatalf("login verify status %d: %s", loginRecorder.Code, loginRecorder.Body.String())
	}
	var loggedIn model.User
	if err := json.Unmarshal(loginRecorder.Body.Bytes(), &loggedIn); err != nil || loggedIn.ID != alice.ID {
		t.Fatalf("unexpected logged in user %q: %v", loginRecorder.Body.String(), err)
	}
	if !strings.Contains(loginRecorder.Header().Get("Set-Cookie"), "shorturl_session=") {
		t.Fatalf("expected session cookie, got %q", loginRecorder.Header().Get("Set-Cookie"))
	}
	if err := server.store.DB.First(&credentialRow, created.ID).Error; err != nil {
		t.Fatalf("reload credential: %v", err)
	}
	if credentialRow.SignCount != 1 || credentialRow.LastUsedAt == nil {
		t.Fatalf("expected updated sign count and last used time: %+v", credentialRow)
	}
	var sessionCount int64
	if err := server.store.DB.Model(&model.Session{}).Where("user_id = ?", alice.ID).Count(&sessionCount).Error; err != nil || sessionCount != 1 {
		t.Fatalf("expected one passkey session, got %d, err=%v", sessionCount, err)
	}
	var loginAudit model.AuditLog
	if err := server.store.DB.Where("user_id = ? AND action = ? AND resource_type = ?", alice.ID, "login", "session").First(&loginAudit).Error; err != nil {
		t.Fatalf("load passkey login audit: %v", err)
	}
	if !strings.Contains(loginAudit.DetailJSON, `"method":"passkey"`) {
		t.Fatalf("unexpected passkey login audit: %+v", loginAudit)
	}

	replayRecorder := serveHandler(t, server.passkeyLoginVerify, loginRequest)
	if replayRecorder.Code != http.StatusUnauthorized {
		t.Fatalf("expected replayed challenge to be rejected, got %d", replayRecorder.Code)
	}

	secondOptionsRecorder := serveHandler(t, server.passkeyLoginOptions, passkeyHTTPRequest(http.MethodPost, "/api/auth/passkey/login/options", testPasskeyOrigin, nil, nil))
	secondOptions := decodeResponse[passkeyOptionsTestResponse](t, secondOptionsRecorder)
	wrongChallengeRequest := passkeyHTTPRequest(http.MethodPost, "/api/auth/passkey/login/verify?challenge_id="+secondOptions.ChallengeID, testPasskeyOrigin, json.RawMessage(passkey.assertionResponse("wrong-challenge", userHandle)), nil)
	if recorder := serveHandler(t, server.passkeyLoginVerify, wrongChallengeRequest); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("expected wrong challenge to be rejected, got %d: %s", recorder.Code, recorder.Body.String())
	}

	if err := server.store.DB.Model(&model.User{}).Where("id = ?", alice.ID).Update("active", false).Error; err != nil {
		t.Fatalf("deactivate user: %v", err)
	}
	inactiveOptionsRecorder := serveHandler(t, server.passkeyLoginOptions, passkeyHTTPRequest(http.MethodPost, "/api/auth/passkey/login/options", testPasskeyOrigin, nil, nil))
	inactiveOptions := decodeResponse[passkeyOptionsTestResponse](t, inactiveOptionsRecorder)
	inactiveRequest := passkeyHTTPRequest(http.MethodPost, "/api/auth/passkey/login/verify?challenge_id="+inactiveOptions.ChallengeID, testPasskeyOrigin, json.RawMessage(passkey.assertionResponse(inactiveOptions.Options.PublicKey.Challenge, userHandle)), nil)
	if recorder := serveHandler(t, server.passkeyLoginVerify, inactiveRequest); recorder.Code != http.StatusUnauthorized {
		t.Fatalf("expected inactive user passkey login to be rejected, got %d: %s", recorder.Code, recorder.Body.String())
	}
	if err := server.store.DB.Model(&model.User{}).Where("id = ?", alice.ID).Update("active", true).Error; err != nil {
		t.Fatalf("reactivate user: %v", err)
	}

	deleteRequest := passkeyHTTPRequest(http.MethodDelete, "/api/auth/passkeys/"+strconv.FormatUint(uint64(created.ID), 10), testPasskeyOrigin, nil, &other)
	if recorder := serveHandler(t, server.deletePasskey, withRouteParam(deleteRequest, "id", strconv.FormatUint(uint64(created.ID), 10))); recorder.Code != http.StatusNotFound {
		t.Fatalf("expected other user passkey delete to be rejected, got %d", recorder.Code)
	}

	expiredChallenge := model.PasskeyChallenge{ID: "expired", Kind: passkeyLoginKind, SessionDataJSON: "{}", ExpiresAt: time.Now().Add(-time.Minute)}
	if err := server.store.DB.Create(&expiredChallenge).Error; err != nil {
		t.Fatalf("create expired challenge: %v", err)
	}
	if err := server.store.Cleanup(context.Background()); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	var expiredCount int64
	if err := server.store.DB.Model(&model.PasskeyChallenge{}).Where("id = ?", expiredChallenge.ID).Count(&expiredCount).Error; err != nil || expiredCount != 0 {
		t.Fatalf("expected expired challenge to be cleaned, count=%d err=%v", expiredCount, err)
	}

	deleteUserRequest := passkeyHTTPRequest(http.MethodDelete, "/api/users/"+strconv.FormatUint(uint64(alice.ID), 10), testPasskeyOrigin, nil, &admin)
	deleteUserRecorder := serveHandler(t, server.deleteUser, withRouteParam(deleteUserRequest, "id", strconv.FormatUint(uint64(alice.ID), 10)))
	if deleteUserRecorder.Code != http.StatusOK {
		t.Fatalf("delete user status %d: %s", deleteUserRecorder.Code, deleteUserRecorder.Body.String())
	}
	var passkeyCount, userSessionCount int64
	if err := server.store.DB.Model(&model.PasskeyCredential{}).Where("user_id = ?", alice.ID).Count(&passkeyCount).Error; err != nil {
		t.Fatalf("count passkeys: %v", err)
	}
	if err := server.store.DB.Model(&model.Session{}).Where("user_id = ?", alice.ID).Count(&userSessionCount).Error; err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if passkeyCount != 0 || userSessionCount != 0 {
		t.Fatalf("expected user deletion to clear passkeys and sessions, got passkeys=%d sessions=%d", passkeyCount, userSessionCount)
	}
}

func TestPasskeyRegisterValidation(t *testing.T) {
	server := newTestServer(t)
	admin := createTestUser(t, server.store.DB, "admin", "admin")
	alice := createTestUser(t, server.store.DB, "alice", "member")
	passkey := newVirtualPasskey(t, testPasskeyHost, testPasskeyOrigin)

	optionsRecorder := serveHandler(t, server.passkeyRegisterOptions, passkeyHTTPRequest(http.MethodPost, "/api/auth/passkeys/register/options", testPasskeyOrigin, nil, &alice))
	options := decodeResponse[passkeyOptionsTestResponse](t, optionsRecorder)
	userHandle, _ := base64.RawURLEncoding.DecodeString(options.Options.PublicKey.User.ID)

	emptyNameRequest := passkeyHTTPRequest(http.MethodPost, "/api/auth/passkeys/register/verify?challenge_id="+options.ChallengeID, testPasskeyOrigin, map[string]any{
		"name":       "   ",
		"credential": passkey.registrationResponse(options.Options.PublicKey.Challenge, userHandle),
	}, &alice)
	if recorder := serveHandler(t, server.passkeyRegisterVerify, emptyNameRequest); recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected empty name to be rejected, got %d: %s", recorder.Code, recorder.Body.String())
	}

	reusedChallengeRequest := passkeyHTTPRequest(http.MethodPost, "/api/auth/passkeys/register/verify?challenge_id="+options.ChallengeID, testPasskeyOrigin, map[string]any{
		"name":       "Laptop",
		"credential": passkey.registrationResponse(options.Options.PublicKey.Challenge, userHandle),
	}, &alice)
	if recorder := serveHandler(t, server.passkeyRegisterVerify, reusedChallengeRequest); recorder.Code != http.StatusBadRequest {
		t.Fatalf("expected consumed challenge to be rejected, got %d", recorder.Code)
	}

	if recorder := registerPasskeyForTest(t, server, alice, passkey, "Laptop"); recorder.Code != http.StatusCreated {
		t.Fatalf("initial registration failed: %d %s", recorder.Code, recorder.Body.String())
	}
	if recorder := registerPasskeyForTest(t, server, alice, passkey, "Duplicate"); recorder.Code != http.StatusConflict {
		t.Fatalf("expected duplicate credential to conflict, got %d: %s", recorder.Code, recorder.Body.String())
	}

	adminPasskey := newVirtualPasskey(t, testPasskeyHost, testPasskeyOrigin)
	if recorder := registerPasskeyForTest(t, server, admin, adminPasskey, "Admin Key"); recorder.Code != http.StatusCreated {
		t.Fatalf("expected admin registration fixture to be prepared, got %d: %s", recorder.Code, recorder.Body.String())
	}
	stolenOptionsRecorder := serveHandler(t, server.passkeyRegisterOptions, passkeyHTTPRequest(http.MethodPost, "/api/auth/passkeys/register/options", testPasskeyOrigin, nil, &admin))
	stolenOptions := decodeResponse[passkeyOptionsTestResponse](t, stolenOptionsRecorder)
	stolenHandle, _ := base64.RawURLEncoding.DecodeString(stolenOptions.Options.PublicKey.User.ID)
	stolenRequest := passkeyHTTPRequest(http.MethodPost, "/api/auth/passkeys/register/verify?challenge_id="+stolenOptions.ChallengeID, testPasskeyOrigin, map[string]any{
		"name":       "Stolen",
		"credential": passkey.registrationResponse(stolenOptions.Options.PublicKey.Challenge, stolenHandle),
	}, &admin)
	if recorder := serveHandler(t, server.passkeyRegisterVerify, stolenRequest); recorder.Code != http.StatusConflict {
		t.Fatalf("expected duplicate credential across users to conflict, got %d: %s", recorder.Code, recorder.Body.String())
	}
}

func TestPasskeyOriginValidation(t *testing.T) {
	server := newTestServer(t)
	for _, testCase := range []struct {
		name       string
		configured string
		origin     string
		host       string
		wantErr    bool
	}{
		{name: "https origin", origin: testPasskeyOrigin, host: testPasskeyHost},
		{name: "localhost http", origin: "http://localhost:5173", host: "localhost:8080"},
		{name: "http non localhost", origin: "http://short.example.com", host: testPasskeyHost, wantErr: true},
		{name: "ip origin", origin: "https://127.0.0.1:8443", host: "127.0.0.1:8443", wantErr: true},
		{name: "origin host mismatch", origin: "https://evil.example.com", host: testPasskeyHost, wantErr: true},
		{name: "configured match", configured: "https://short.example.com", origin: "https://short.example.com", host: testPasskeyHost},
		{name: "configured different port", configured: "https://short.example.com", origin: "https://short.example.com:8443", host: testPasskeyHost},
		{name: "configured mismatch", configured: "https://short.example.com", origin: "https://other.example.com", host: "other.example.com", wantErr: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.configured == "" {
				server.config.ServerURL = ""
			}
			server.store.DB.Model(&model.Setting{}).Where("key = ?", settings.ServerURL).Update("value", testCase.configured)
			server.reloadRuntimeSettings()
			request := httptest.NewRequest(http.MethodPost, "https://"+testCase.host+"/api/auth/passkey/login/options", nil)
			request.Host = testCase.host
			request.Header.Set("Origin", testCase.origin)
			_, _, err := server.passkeyOrigin(request)
			if testCase.wantErr && err == nil {
				t.Fatalf("expected origin %q (host %q, configured %q) to be rejected", testCase.origin, testCase.host, testCase.configured)
			}
			if !testCase.wantErr && err != nil {
				t.Fatalf("expected origin %q (host %q, configured %q) to be accepted, got %v", testCase.origin, testCase.host, testCase.configured, err)
			}
		})
	}
}

func withRouteParam(request *http.Request, key, value string) *http.Request {
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add(key, value)
	return request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
}
