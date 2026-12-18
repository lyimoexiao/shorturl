package httpapi

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/google/uuid"
	"github.com/lyimoexiao/shorturl/internal/model"
	"gorm.io/gorm"
)

const (
	passkeyRPDisplayName  = "ShortURL"
	passkeyChallengeTTL   = 5 * time.Minute
	passkeyLoginKind      = "login"
	passkeyRegisterKind   = "register"
	maxPasskeyNameLength  = 100
	maxPasskeyResponseLen = 2 << 20
)

type passkeyOptionsResponse struct {
	ChallengeID string `json:"challenge_id"`
	Options     any    `json:"options"`
}

type passkeyRegisterVerifyRequest struct {
	Name       string          `json:"name"`
	Credential json.RawMessage `json:"credential"`
}

type passkeyView struct {
	ID             uint       `json:"id"`
	Name           string     `json:"name"`
	SignCount      uint32     `json:"sign_count"`
	AAGUID         string     `json:"aaguid,omitempty"`
	BackupEligible bool       `json:"backup_eligible"`
	BackupState    bool       `json:"backup_state"`
	CreatedAt      time.Time  `json:"created_at"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
}

type passkeyUser struct {
	user        model.User
	credentials []webauthn.Credential
}

func (u passkeyUser) WebAuthnID() []byte {
	sum := sha256.Sum256([]byte("shorturl:user:" + strconv.FormatUint(uint64(u.user.ID), 10)))
	return sum[:16]
}

func (u passkeyUser) WebAuthnName() string {
	return u.user.Username
}

func (u passkeyUser) WebAuthnDisplayName() string {
	return u.user.Username
}

func (u passkeyUser) WebAuthnCredentials() []webauthn.Credential {
	return u.credentials
}

func (s *Server) passkeyLoginOptions(w http.ResponseWriter, r *http.Request) {
	origin, rpID, err := s.passkeyOrigin(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	wa, err := newPasskeyWebAuthn(origin, rpID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "passkeys are not available for this origin")
		return
	}
	assertion, session, err := wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start passkey login")
		return
	}
	session.Origin = origin
	session.RelyingPartyID = rpID
	challengeID, err := s.createPasskeyChallenge(passkeyLoginKind, nil, session)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create passkey challenge")
		return
	}
	writeJSON(w, http.StatusOK, passkeyOptionsResponse{ChallengeID: challengeID, Options: assertion})
}

func (s *Server) passkeyLoginVerify(w http.ResponseWriter, r *http.Request) {
	challengeID := strings.TrimSpace(r.URL.Query().Get("challenge_id"))
	session, _, err := s.consumePasskeyChallenge(challengeID, passkeyLoginKind)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "passkey login failed")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxPasskeyResponseLen))
	if err != nil || len(body) == 0 {
		writeError(w, http.StatusBadRequest, "invalid passkey response")
		return
	}
	parsedResponse, err := protocol.ParseCredentialRequestResponseBytes(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid passkey response")
		return
	}
	origin, rpID, err := s.passkeyOrigin(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	wa, err := newPasskeyWebAuthn(origin, rpID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "passkeys are not available for this origin")
		return
	}
	var matchedUser passkeyUser
	var matchedCredential *model.PasskeyCredential
	_, credential, err := wa.ValidatePasskeyLogin(func(rawID, _ []byte) (webauthn.User, error) {
		user, row, lookupErr := s.passkeyUserForCredential(rawID)
		if lookupErr != nil {
			return nil, lookupErr
		}
		matchedUser = user
		matchedCredential = row
		return user, nil
	}, *session, parsedResponse)
	if err != nil || matchedCredential == nil || matchedUser.user.ID == 0 {
		writeError(w, http.StatusUnauthorized, "passkey login failed")
		return
	}
	credentialJSON, err := json.Marshal(credential)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update passkey")
		return
	}
	now := time.Now()
	if err := s.store.DB.Model(&model.PasskeyCredential{}).Where("id = ?", matchedCredential.ID).Updates(map[string]any{
		"credential_json": string(credentialJSON),
		"sign_count":      credential.Authenticator.SignCount,
		"last_used_at":    &now,
	}).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not update passkey")
		return
	}
	if err := s.createSession(w, r, matchedUser.user); err != nil {
		writeError(w, http.StatusInternalServerError, "could not create session")
		return
	}
	s.audit(&matchedUser.user.ID, "login", "session", "", s.clientIP(r), map[string]any{"method": "passkey", "passkey": matchedCredential.Name})
	writeJSON(w, http.StatusOK, matchedUser.user)
}

func (s *Server) passkeyRegisterOptions(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	origin, rpID, err := s.passkeyOrigin(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	wa, err := newPasskeyWebAuthn(origin, rpID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "passkeys are not available for this origin")
		return
	}
	user, _, err := loadPasskeyUser(s.store.DB, current)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load passkeys")
		return
	}
	options := []webauthn.RegistrationOption{
		webauthn.WithResidentKeyRequirement(protocol.ResidentKeyRequirementRequired),
	}
	if len(user.credentials) > 0 {
		exclusions := make([]protocol.CredentialDescriptor, 0, len(user.credentials))
		for _, credential := range user.credentials {
			exclusions = append(exclusions, credential.Descriptor())
		}
		options = append(options, webauthn.WithExclusions(exclusions))
	}
	creation, session, err := wa.BeginRegistration(user, options...)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not start passkey registration")
		return
	}
	session.Origin = origin
	session.RelyingPartyID = rpID
	userID := current.ID
	challengeID, err := s.createPasskeyChallenge(passkeyRegisterKind, &userID, session)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create passkey challenge")
		return
	}
	writeJSON(w, http.StatusOK, passkeyOptionsResponse{ChallengeID: challengeID, Options: creation})
}

func (s *Server) passkeyRegisterVerify(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	challengeID := strings.TrimSpace(r.URL.Query().Get("challenge_id"))
	session, challenge, err := s.consumePasskeyChallenge(challengeID, passkeyRegisterKind)
	if err != nil || challenge.UserID == nil || *challenge.UserID != current.ID {
		writeError(w, http.StatusBadRequest, "invalid or expired passkey challenge")
		return
	}
	var input passkeyRegisterVerifyRequest
	if !decodeJSON(w, r, &input) {
		return
	}
	name := strings.TrimSpace(input.Name)
	if name == "" || utf8.RuneCountInString(name) > maxPasskeyNameLength {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("passkey name is required and must be at most %d characters", maxPasskeyNameLength))
		return
	}
	if len(input.Credential) == 0 {
		writeError(w, http.StatusBadRequest, "passkey credential is required")
		return
	}
	parsedResponse, err := protocol.ParseCredentialCreationResponseBytes(input.Credential)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid passkey response")
		return
	}
	origin, rpID, err := s.passkeyOrigin(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	wa, err := newPasskeyWebAuthn(origin, rpID)
	if err != nil {
		writeError(w, http.StatusBadRequest, "passkeys are not available for this origin")
		return
	}
	user, _, err := loadPasskeyUser(s.store.DB, current)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not load passkeys")
		return
	}
	credential, err := wa.CreateCredential(user, *session, parsedResponse)
	if err != nil {
		writeError(w, http.StatusBadRequest, "passkey verification failed")
		return
	}
	credentialID := base64.RawURLEncoding.EncodeToString(credential.ID)
	var existing model.PasskeyCredential
	if err := s.store.DB.Where("credential_id = ?", credentialID).First(&existing).Error; err == nil {
		writeError(w, http.StatusConflict, "this passkey is already registered")
		return
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		writeError(w, http.StatusInternalServerError, "could not check passkey")
		return
	}
	credentialJSON, err := json.Marshal(credential)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not store passkey")
		return
	}
	row := model.PasskeyCredential{
		UserID:         current.ID,
		Name:           name,
		CredentialID:   credentialID,
		CredentialJSON: string(credentialJSON),
		SignCount:      credential.Authenticator.SignCount,
	}
	if err := s.store.DB.Create(&row).Error; err != nil {
		writeError(w, http.StatusConflict, "this passkey is already registered")
		return
	}
	s.audit(&current.ID, "create", "passkey", strconv.FormatUint(uint64(row.ID), 10), s.clientIP(r), map[string]any{"name": name})
	writeJSON(w, http.StatusCreated, passkeyViewOf(row))
}

func (s *Server) listPasskeys(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	var rows []model.PasskeyCredential
	if err := s.store.DB.Where("user_id = ?", current.ID).Order("id ASC").Find(&rows).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not load passkeys")
		return
	}
	result := make([]passkeyView, 0, len(rows))
	for _, row := range rows {
		result = append(result, passkeyViewOf(row))
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) deletePasskey(w http.ResponseWriter, r *http.Request) {
	current := currentUser(r)
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id == 0 {
		writeError(w, http.StatusBadRequest, "invalid passkey id")
		return
	}
	var row model.PasskeyCredential
	if err := s.store.DB.Where("id = ? AND user_id = ?", id, current.ID).First(&row).Error; err != nil {
		writeError(w, http.StatusNotFound, "passkey not found")
		return
	}
	if err := s.store.DB.Delete(&row).Error; err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete passkey")
		return
	}
	s.audit(&current.ID, "delete", "passkey", strconv.FormatUint(id, 10), s.clientIP(r), map[string]any{"name": row.Name})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) passkeyOrigin(r *http.Request) (string, string, error) {
	configured := strings.TrimSpace(s.settingsSnapshot().ServerURL)
	if configured == "" {
		configured = strings.TrimSpace(s.config.ServerURL)
	}
	originHeader := strings.TrimSpace(r.Header.Get("Origin"))
	var origin string
	if configured != "" {
		parsed, err := url.Parse(configured)
		if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return "", "", errors.New("invalid external server URL")
		}
		rpID := strings.ToLower(parsed.Hostname())
		origin = strings.ToLower(parsed.Scheme) + "://" + parsed.Host
		if originHeader != "" {
			headerParsed, headerErr := url.Parse(originHeader)
			if headerErr != nil || headerParsed.Host == "" || headerParsed.User != nil || (headerParsed.Scheme != "http" && headerParsed.Scheme != "https") {
				return "", "", errors.New("invalid request origin")
			}
			if !strings.EqualFold(strings.ToLower(headerParsed.Hostname()), rpID) {
				return "", "", errors.New("current origin does not match the configured server URL")
			}
			origin = strings.ToLower(headerParsed.Scheme) + "://" + headerParsed.Host
		}
		return validatePasskeyOrigin(origin, rpID)
	}
	candidate := originHeader
	if candidate == "" {
		candidate = s.publicBaseURL(r)
	}
	parsed, err := url.Parse(candidate)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", "", errors.New("unable to determine request origin")
	}
	rpID := strings.ToLower(parsed.Hostname())
	requestHost := strings.TrimSpace(r.Host)
	if forwarded := firstForwardedValue(r.Header.Get("X-Forwarded-Host")); forwarded != "" {
		requestHost = forwarded
	}
	requestHostname := strings.ToLower(hostWithoutPort(requestHost))
	if requestHostname != "" && rpID != requestHostname {
		return "", "", errors.New("current origin does not match the request host")
	}
	origin = strings.ToLower(parsed.Scheme) + "://" + parsed.Host
	return validatePasskeyOrigin(origin, rpID)
}

func validatePasskeyOrigin(origin, rpID string) (string, string, error) {
	if err := protocol.ValidateRPID(rpID); err != nil {
		return "", "", errors.New("passkeys require a domain name and do not support IP addresses")
	}
	if !strings.HasPrefix(origin, "https://") && rpID != "localhost" {
		return "", "", errors.New("passkeys require HTTPS except on localhost")
	}
	return origin, rpID, nil
}

func newPasskeyWebAuthn(origin, rpID string) (*webauthn.WebAuthn, error) {
	return webauthn.New(&webauthn.Config{
		RPID:          rpID,
		RPDisplayName: passkeyRPDisplayName,
		RPOrigins:     []string{origin},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			UserVerification:   protocol.VerificationRequired,
			ResidentKey:        protocol.ResidentKeyRequirementRequired,
			RequireResidentKey: protocol.ResidentKeyRequired(),
		},
	})
}

func (s *Server) createPasskeyChallenge(kind string, userID *uint, session *webauthn.SessionData) (string, error) {
	_ = s.store.DB.Where("expires_at < ?", time.Now()).Delete(&model.PasskeyChallenge{}).Error
	data, err := json.Marshal(session)
	if err != nil {
		return "", err
	}
	row := model.PasskeyChallenge{
		ID:              randomToken(24),
		UserID:          userID,
		Kind:            kind,
		SessionDataJSON: string(data),
		ExpiresAt:       time.Now().Add(passkeyChallengeTTL),
	}
	if err := s.store.DB.Create(&row).Error; err != nil {
		return "", err
	}
	return row.ID, nil
}

func (s *Server) consumePasskeyChallenge(id, kind string) (*webauthn.SessionData, *model.PasskeyChallenge, error) {
	if id == "" || len(id) > 64 {
		return nil, nil, gorm.ErrRecordNotFound
	}
	var row model.PasskeyChallenge
	var session webauthn.SessionData
	err := s.store.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("id = ? AND kind = ? AND expires_at > ?", id, kind, time.Now()).First(&row).Error; err != nil {
			return err
		}
		result := tx.Where("id = ?", row.ID).Delete(&model.PasskeyChallenge{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return json.Unmarshal([]byte(row.SessionDataJSON), &session)
	})
	if err != nil {
		return nil, nil, err
	}
	return &session, &row, nil
}

func loadPasskeyUser(db *gorm.DB, user model.User) (passkeyUser, []model.PasskeyCredential, error) {
	var rows []model.PasskeyCredential
	if err := db.Where("user_id = ?", user.ID).Order("id ASC").Find(&rows).Error; err != nil {
		return passkeyUser{}, nil, err
	}
	credentials := make([]webauthn.Credential, 0, len(rows))
	for _, row := range rows {
		var credential webauthn.Credential
		if err := json.Unmarshal([]byte(row.CredentialJSON), &credential); err != nil {
			continue
		}
		credentials = append(credentials, credential)
	}
	return passkeyUser{user: user, credentials: credentials}, rows, nil
}

func (s *Server) passkeyUserForCredential(rawID []byte) (passkeyUser, *model.PasskeyCredential, error) {
	credentialID := base64.RawURLEncoding.EncodeToString(rawID)
	var row model.PasskeyCredential
	if err := s.store.DB.Where("credential_id = ?", credentialID).First(&row).Error; err != nil {
		return passkeyUser{}, nil, err
	}
	var user model.User
	if err := s.store.DB.Where("id = ? AND active = ?", row.UserID, true).First(&user).Error; err != nil {
		return passkeyUser{}, nil, err
	}
	passkey, _, err := loadPasskeyUser(s.store.DB, user)
	if err != nil {
		return passkeyUser{}, nil, err
	}
	return passkey, &row, nil
}

func passkeyViewOf(row model.PasskeyCredential) passkeyView {
	view := passkeyView{
		ID:         row.ID,
		Name:       row.Name,
		SignCount:  row.SignCount,
		CreatedAt:  row.CreatedAt,
		LastUsedAt: row.LastUsedAt,
	}
	var credential webauthn.Credential
	if err := json.Unmarshal([]byte(row.CredentialJSON), &credential); err != nil {
		return view
	}
	view.BackupEligible = credential.Flags.BackupEligible
	view.BackupState = credential.Flags.BackupState
	if len(credential.Authenticator.AAGUID) > 0 {
		if aaguid, err := uuid.FromBytes(credential.Authenticator.AAGUID); err == nil {
			view.AAGUID = aaguid.String()
		}
	}
	return view
}

func hostWithoutPort(host string) string {
	if parsed, err := url.Parse("//" + host); err == nil {
		return parsed.Hostname()
	}
	return host
}
