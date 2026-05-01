package hookserver

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/authzed/spicebox/internal/debuglog"
	"github.com/authzed/spicebox/internal/translator"
)

// grantPayload is the data that gets signed.
type grantPayload struct {
	PermissionSet *translator.PermissionSet `json:"permission_set"`
	Timestamp     time.Time                 `json:"timestamp"`
}

// signGrant produces a signed token: base64(payload).base64(hmac).
func signGrant(key []byte, ps *translator.PermissionSet) (string, error) {
	payload := grantPayload{
		PermissionSet: ps,
		Timestamp:     time.Now().UTC(),
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal grant payload: %w", err)
	}

	payloadB64 := base64.RawURLEncoding.EncodeToString(payloadJSON)

	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payloadB64))
	sig := mac.Sum(nil)
	sigB64 := base64.RawURLEncoding.EncodeToString(sig)

	return payloadB64 + "." + sigB64, nil
}

// verifyGrant checks the HMAC and timestamp, returning the PermissionSet.
// maxAgeSec is the maximum age of the token in seconds.
func verifyGrant(key []byte, token string, maxAgeSec int) (*translator.PermissionSet, error) {
	parts := strings.SplitN(token, ".", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid grant token format")
	}

	payloadB64, sigB64 := parts[0], parts[1]

	sig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil {
		return nil, fmt.Errorf("decode signature: %w", err)
	}

	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payloadB64))
	expected := mac.Sum(nil)
	if !hmac.Equal(sig, expected) {
		return nil, fmt.Errorf("invalid signature")
	}

	payloadJSON, err := base64.RawURLEncoding.DecodeString(payloadB64)
	if err != nil {
		return nil, fmt.Errorf("decode payload: %w", err)
	}

	var payload grantPayload
	if err := json.Unmarshal(payloadJSON, &payload); err != nil {
		return nil, fmt.Errorf("unmarshal payload: %w", err)
	}

	age := time.Since(payload.Timestamp)
	if age > time.Duration(maxAgeSec)*time.Second {
		return nil, fmt.Errorf("grant expired (age: %v)", age)
	}
	if age < -time.Minute {
		return nil, fmt.Errorf("grant timestamp in future")
	}

	return payload.PermissionSet, nil
}

// maxPendingGrants is the maximum number of unconfirmed grant tokens allowed.
// Each /spicebox-grant invocation adds one entry; confirming or expiring removes it.
// A reasonable cap prevents unbounded growth from repeated prepare-without-confirm cycles.
const maxPendingGrants = 3

// pendingSet tracks grant tokens that the hook has blessed for confirmation.
type pendingSet struct {
	mu      sync.Mutex
	entries map[string]time.Time
}

func newPendingSet() *pendingSet {
	return &pendingSet{entries: make(map[string]time.Time)}
}

// Add inserts a grant hash into the pending set. It evicts expired entries
// first to avoid false capacity rejections when tokens are stale.
func (p *pendingSet) Add(hash string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.evictExpiredLocked(time.Duration(grantMaxAgeSec) * time.Second)

	if len(p.entries) >= maxPendingGrants {
		return fmt.Errorf("too many pending grants (%d); confirm or wait for existing grants to expire before requesting new ones", len(p.entries))
	}
	p.entries[hash] = time.Now()
	return nil
}

func (p *pendingSet) addWithTime(hash string, t time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.entries[hash] = t
}

func (p *pendingSet) Consume(hash string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.entries[hash]; ok {
		delete(p.entries, hash)
		return true
	}
	return false
}

func (p *pendingSet) cleanup(maxAge time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.evictExpiredLocked(maxAge)
}

// evictExpiredLocked removes entries older than maxAge. Caller must hold p.mu.
func (p *pendingSet) evictExpiredLocked(maxAge time.Duration) {
	cutoff := time.Now().Add(-maxAge)
	for hash, t := range p.entries {
		if t.Before(cutoff) {
			delete(p.entries, hash)
		}
	}
}

// hashToken computes SHA-256 of a signed grant token string.
func hashToken(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// TranslateFn abstracts the translator call so tests can mock it.
type TranslateFn func(ctx context.Context, prompt string) (*translator.TranslateResult, error)

// WriteRelsFn abstracts writing relationships to SpiceDB.
type WriteRelsFn func(ctx context.Context, ps *translator.PermissionSet) error

// SandboxCheckFn checks a PermissionSet against the OS sandbox profile and
// returns warnings for permissions that would be blocked at the OS level.
// Returns nil if no sandbox is active or all permissions are compatible.
type SandboxCheckFn func(ps *translator.PermissionSet) []string

// ExclusionCheckFn checks a PermissionSet against the session's exclusion
// rules and returns descriptions of any conflicts. A non-empty return means
// the grant would be blocked by existing exclusion rules.
type ExclusionCheckFn func(ps *translator.PermissionSet) []string

// GrantHandler handles the /grant/prepare and /grant/confirm endpoints.
type GrantHandler struct {
	signingKey       []byte
	sessionToken     string
	cwd              string
	pending          *pendingSet
	translateFn      TranslateFn
	writeRelsFn      WriteRelsFn
	sandboxCheckFn   SandboxCheckFn
	exclusionCheckFn ExclusionCheckFn
}

func NewGrantHandler(signingKey []byte, sessionToken, cwd string, translateFn TranslateFn, writeRelsFn WriteRelsFn, sandboxCheckFn SandboxCheckFn, exclusionCheckFn ExclusionCheckFn) *GrantHandler {
	return &GrantHandler{
		signingKey:       signingKey,
		sessionToken:     sessionToken,
		cwd:              cwd,
		pending:          newPendingSet(),
		translateFn:      translateFn,
		writeRelsFn:      writeRelsFn,
		sandboxCheckFn:   sandboxCheckFn,
		exclusionCheckFn: exclusionCheckFn,
	}
}

type grantPrepareRequest struct {
	Token  string `json:"token"`
	Prompt string `json:"prompt"`
}

type grantPrepareResponse struct {
	Summary        []string `json:"summary"`
	SignedGrant    string   `json:"signed_grant"`
	SandboxWarnings []string `json:"sandbox_warnings,omitempty"`
}

type grantConfirmRequest struct {
	SignedGrant string `json:"signed_grant"`
}

type grantConfirmResponse struct {
	Granted []string `json:"granted"`
}

type grantErrorResponse struct {
	Error string `json:"error"`
}

const grantMaxAgeSec = 15 * 60

func (gh *GrantHandler) HandlePrepare(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req grantPrepareRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	if req.Token != gh.sessionToken {
		writeJSONError(w, http.StatusUnauthorized, "invalid session token")
		return
	}

	if req.Prompt == "" {
		writeJSONError(w, http.StatusBadRequest, "prompt is required")
		return
	}

	debuglog.Printf("grant/prepare: translating prompt: %q", req.Prompt)

	result, err := gh.translateFn(r.Context(), req.Prompt)
	if err != nil {
		debuglog.Printf("grant/prepare: translation error: %v", err)
		writeJSONError(w, http.StatusInternalServerError, "translation failed: "+err.Error())
		return
	}

	if result.Permissions == nil {
		msg := "could not translate permissions"
		if result.Clarification != "" {
			msg = result.Clarification
		}
		writeJSONError(w, http.StatusBadRequest, msg)
		return
	}

	descs := translator.Describe(result.Permissions)
	summary := make([]string, 0, len(descs))
	for _, d := range descs {
		summary = append(summary, d.Description)
	}

	// Check for explicit exclusion rules in the grant. Grants cannot modify
	// exclusion rules; those are set at session startup only.
	if exclusions := translator.HasExplicitExclusions(result.Permissions); len(exclusions) > 0 {
		debuglog.Printf("grant/prepare: rejected — grant contains exclusion rules: %v", exclusions)
		writeJSONError(w, http.StatusConflict, fmt.Sprintf(
			"grants cannot modify exclusion rules (exclusion rules are fixed at session startup and cannot be added or changed by grants): %s",
			strings.Join(exclusions, "; ")))
		return
	}

	// Check if the grant's permissions conflict with existing session exclusions.
	if gh.exclusionCheckFn != nil {
		if conflicts := gh.exclusionCheckFn(result.Permissions); len(conflicts) > 0 {
			debuglog.Printf("grant/prepare: rejected — conflicts with session exclusion rules: %v", conflicts)
			writeJSONError(w, http.StatusConflict, fmt.Sprintf(
				"the requested permissions conflict with session exclusion rules and cannot be granted: %s",
				strings.Join(conflicts, "; ")))
			return
		}
	}

	// Check for sandbox incompatibilities.
	var sandboxWarnings []string
	if gh.sandboxCheckFn != nil {
		sandboxWarnings = gh.sandboxCheckFn(result.Permissions)
		if len(sandboxWarnings) > 0 && len(sandboxWarnings) >= len(descs) {
			// All requested permissions would be blocked by the sandbox.
			writeJSONError(w, http.StatusConflict, fmt.Sprintf(
				"all requested permissions would be blocked by the OS sandbox (sandbox rules are fixed at session startup and cannot be changed dynamically): %s",
				strings.Join(sandboxWarnings, "; ")))
			return
		}
	}

	token, err := signGrant(gh.signingKey, result.Permissions)
	if err != nil {
		debuglog.Printf("grant/prepare: signing error: %v", err)
		writeJSONError(w, http.StatusInternalServerError, "failed to sign grant")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(grantPrepareResponse{
		Summary:         summary,
		SignedGrant:     token,
		SandboxWarnings: sandboxWarnings,
	})
}

func (gh *GrantHandler) HandleConfirm(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req grantConfirmRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	hash := hashToken(req.SignedGrant)
	if !gh.pending.Consume(hash) {
		debuglog.Printf("grant/confirm: token hash not in pending set (hook bypass?)")
		writeJSONError(w, http.StatusForbidden, "grant not authorized")
		return
	}

	ps, err := verifyGrant(gh.signingKey, req.SignedGrant, grantMaxAgeSec)
	if err != nil {
		debuglog.Printf("grant/confirm: verification failed: %v", err)
		status := http.StatusForbidden
		msg := "grant not authorized"
		if strings.Contains(err.Error(), "expired") {
			status = http.StatusGone
			msg = "grant expired, please run /spicebox-grant again"
		}
		writeJSONError(w, status, msg)
		return
	}

	// Materialize snapshot_existing exclusions at grant time so "existing"
	// reflects the filesystem at confirmation, not at translation.
	materializedPS, materializeWarnings, materializeErr := translator.Materialize(r.Context(), ps, gh.cwd, translator.DefaultMaterializeOptions())
	if materializeErr != nil {
		debuglog.Printf("grant/confirm: materialize error: %v", materializeErr)
		writeJSONError(w, http.StatusInternalServerError, "failed to materialize grant: "+materializeErr.Error())
		return
	}
	for _, warn := range materializeWarnings {
		debuglog.Printf("grant/confirm: materialize warning: %s", warn)
	}
	ps = materializedPS

	if err := gh.writeRelsFn(r.Context(), ps); err != nil {
		debuglog.Printf("grant/confirm: write relationships error: %v", err)
		writeJSONError(w, http.StatusInternalServerError, "failed to write permissions: "+err.Error())
		return
	}

	descs := translator.Describe(ps)
	granted := make([]string, 0, len(descs))
	for _, d := range descs {
		granted = append(granted, d.Description)
	}

	debuglog.Printf("grant/confirm: granted %d permissions", len(granted))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(grantConfirmResponse{
		Granted: granted,
	})
}

func (gh *GrantHandler) Pending() *pendingSet {
	return gh.pending
}

func (gh *GrantHandler) SigningKey() []byte {
	return gh.signingKey
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(grantErrorResponse{Error: msg})
}
