package httpapi

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"cpanel/internal/agentv2"
	"cpanel/internal/domain"
	"cpanel/internal/securebox"
	"cpanel/internal/store"
)

const (
	agentV2HandshakeSkew = 2 * time.Minute
	agentV2NonceTTL      = 5 * time.Minute
	agentV2SessionTTL    = 2 * time.Hour
)

var errIdentityStoreUnavailable = errors.New("Agent identity store unavailable")

type agentV2SessionRecord struct {
	session    *agentv2.Session
	machine    domain.AgentMachine
	expiresAt  time.Time
	publicKey  ed25519.PublicKey
	enrolledAt time.Time
}

type agentV2Service struct {
	store *store.Store
	box   *securebox.Box

	identityMu sync.Mutex
	identity   ed25519.PrivateKey

	sessionsMu       sync.RWMutex
	sessions         map[string]agentV2SessionRecord
	nextSessionSweep time.Time

	noncesMu sync.Mutex
	nonces   map[string]time.Time
}

func newAgentV2Service(dataStore *store.Store, box *securebox.Box) *agentV2Service {
	return &agentV2Service{
		store:    dataStore,
		box:      box,
		sessions: make(map[string]agentV2SessionRecord),
		nonces:   make(map[string]time.Time),
	}
}

func (s *agentV2Service) panelPublicKey(ctx context.Context) (ed25519.PublicKey, error) {
	identity, err := s.panelIdentity(ctx)
	if err != nil {
		return nil, err
	}
	return identity.Public().(ed25519.PublicKey), nil
}

func (s *agentV2Service) panelIdentity(ctx context.Context) (ed25519.PrivateKey, error) {
	s.identityMu.Lock()
	var identityToCache ed25519.PrivateKey
	defer func() {
		s.identityMu.Unlock()
		if len(identityToCache) > 0 {
			s.store.AfterCommit(ctx, func() {
				s.identityMu.Lock()
				s.identity = identityToCache
				s.identityMu.Unlock()
			})
		}
	}()
	if len(s.identity) == ed25519.PrivateKeySize {
		return s.identity, nil
	}

	stored, err := s.store.AgentPanelIdentity(ctx)
	if errors.Is(err, store.ErrNotFound) {
		publicKey, privateKey, generateErr := agentv2.GenerateIdentity()
		if generateErr != nil {
			return nil, generateErr
		}
		seedJSON, marshalErr := json.Marshal(base64.RawURLEncoding.EncodeToString(privateKey.Seed()))
		if marshalErr != nil {
			return nil, marshalErr
		}
		sealed, sealErr := s.box.Seal(seedJSON)
		if sealErr != nil {
			return nil, sealErr
		}
		if createErr := s.store.CreateAgentPanelIdentity(ctx, sealed, publicKey); createErr != nil {
			return nil, createErr
		}
		stored, err = s.store.AgentPanelIdentity(ctx)
	}
	if err != nil {
		return nil, err
	}
	plain, err := s.box.Open(stored.PrivateKey)
	if err != nil {
		return nil, fmt.Errorf("open panel identity: %w", err)
	}
	var encodedSeed string
	if err := json.Unmarshal(plain, &encodedSeed); err != nil {
		return nil, fmt.Errorf("decode panel identity seed: %w", err)
	}
	seed, err := base64.RawURLEncoding.DecodeString(encodedSeed)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("stored panel identity seed is invalid")
	}
	privateKey := ed25519.NewKeyFromSeed(seed)
	if !hmac.Equal(privateKey.Public().(ed25519.PublicKey), stored.PublicKey) {
		return nil, errors.New("stored panel identity public key does not match its private key")
	}
	identityToCache = privateKey
	return privateKey, nil
}

func (s *agentV2Service) acceptHandshake(ctx context.Context, request agentv2.HandshakeRequest, now time.Time) (agentv2.HandshakeResponse, error) {
	if err := agentv2.ValidateHandshakeShape(request, now, agentV2HandshakeSkew); err != nil {
		return agentv2.HandshakeResponse{}, err
	}
	claimedIdentity, err := agentv2.IdentityPublic(request)
	if err != nil {
		return agentv2.HandshakeResponse{}, err
	}

	identity, identityErr := s.store.AgentIdentity(ctx, request.MachineID)
	switch {
	case identityErr == nil:
		if identity.Status != "active" || !agentv2.VerifyIdentity(request, ed25519.PublicKey(identity.PublicKey)) {
			return agentv2.HandshakeResponse{}, errors.New("Agent identity verification failed")
		}
	case !errors.Is(identityErr, store.ErrNotFound):
		return agentv2.HandshakeResponse{}, errors.Join(errIdentityStoreUnavailable, identityErr)
	default:
		enrollmentKey, enrollmentHash, keyErr := s.enrollmentKey(ctx, request.MachineID)
		if keyErr != nil && !errors.Is(keyErr, store.ErrNotFound) {
			return agentv2.HandshakeResponse{}, errors.Join(errIdentityStoreUnavailable, keyErr)
		}
		if keyErr != nil || !agentv2.VerifyEnrollment(request, enrollmentKey) {
			return agentv2.HandshakeResponse{}, errors.New("Agent enrollment verification failed")
		}
		identity.EnrolledAt, err = s.store.EnrollAgentIdentity(ctx, request.MachineID, claimedIdentity, enrollmentHash)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) && !errors.Is(err, store.ErrConflict) {
				return agentv2.HandshakeResponse{}, errors.Join(errIdentityStoreUnavailable, err)
			}
			return agentv2.HandshakeResponse{}, err
		}
	}
	if !s.reserveNonce(request.MachineID, request.Nonce, now) {
		return agentv2.HandshakeResponse{}, errors.New("Agent handshake was replayed")
	}
	panelIdentity, err := s.panelIdentity(ctx)
	if err != nil {
		return agentv2.HandshakeResponse{}, errors.Join(errIdentityStoreUnavailable, err)
	}
	response, session, err := agentv2.NewServerHandshake(request, panelIdentity, true, now)
	if err != nil {
		return agentv2.HandshakeResponse{}, err
	}
	if err := s.store.TouchAgentV2(ctx, request.MachineID, claimedIdentity, identity.EnrolledAt); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return agentv2.HandshakeResponse{}, err
		}
		return agentv2.HandshakeResponse{}, errors.Join(errIdentityStoreUnavailable, err)
	}
	s.rememberSession(session.ID(), agentV2SessionRecord{
		session: session, machine: domain.AgentMachine{ID: request.MachineID}, expiresAt: now.Add(agentV2SessionTTL),
		publicKey: claimedIdentity, enrolledAt: identity.EnrolledAt,
	}, now)
	return response, nil
}

// Agents normally reconnect with a new session ID and never revisit the expired
// one. Sweep on admission so old sessions cannot accumulate across reconnects.
func (s *agentV2Service) rememberSession(id string, record agentV2SessionRecord, now time.Time) {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	if !now.Before(s.nextSessionSweep) {
		for key, old := range s.sessions {
			if !now.Before(old.expiresAt) {
				delete(s.sessions, key)
			}
		}
		s.nextSessionSweep = now.Add(time.Minute)
	}
	s.sessions[id] = record
}

func (s *agentV2Service) enrollmentKey(ctx context.Context, machineID string) ([]byte, []byte, error) {
	sealed, hash, err := s.store.AgentEnrollmentCredential(ctx, machineID)
	if err != nil {
		return nil, nil, err
	}
	plain, err := s.box.Open(sealed)
	if err != nil {
		return nil, nil, err
	}
	var key string
	if err := json.Unmarshal(plain, &key); err != nil || len(key) < 32 {
		return nil, nil, errors.New("Agent enrollment key is unavailable")
	}
	return []byte(key), hash, nil
}

func (s *agentV2Service) sessionForEnvelope(ctx context.Context, envelope []byte, now time.Time) (agentV2SessionRecord, error) {
	sessionID, err := agentv2.SessionIDFromEnvelope(envelope)
	if err != nil {
		return agentV2SessionRecord{}, err
	}
	return s.sessionByID(ctx, sessionID, now)
}

func (s *agentV2Service) sessionByID(ctx context.Context, sessionID string, now time.Time) (agentV2SessionRecord, error) {
	s.sessionsMu.RLock()
	record, ok := s.sessions[sessionID]
	s.sessionsMu.RUnlock()
	if !ok || !now.Before(record.expiresAt) {
		if ok {
			s.deleteSession(sessionID)
		}
		return agentV2SessionRecord{}, errors.New("encrypted Agent session is unavailable")
	}
	// Re-read the enrollment as well as machine status. A reset may have
	// committed on another panel process, even with the same key re-enrolled.
	machine, err := s.store.AgentSessionMachine(ctx, record.machine.ID, record.publicKey, record.enrolledAt)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			s.deleteSession(sessionID)
		}
		if !errors.Is(err, store.ErrNotFound) {
			return agentV2SessionRecord{}, errors.Join(errIdentityStoreUnavailable, err)
		}
		return agentV2SessionRecord{}, err
	}
	record.machine = machine
	return record, nil
}

func (s *agentV2Service) deleteSession(sessionID string) {
	s.sessionsMu.Lock()
	delete(s.sessions, sessionID)
	s.sessionsMu.Unlock()
}

func (s *agentV2Service) deleteMachineSessions(machineID string) {
	s.sessionsMu.Lock()
	for sessionID, record := range s.sessions {
		if record.machine.ID == machineID {
			delete(s.sessions, sessionID)
		}
	}
	s.sessionsMu.Unlock()
}

func (s *agentV2Service) reserveNonce(machineID, nonce string, now time.Time) bool {
	s.noncesMu.Lock()
	defer s.noncesMu.Unlock()
	for key, expiresAt := range s.nonces {
		if now.After(expiresAt) {
			delete(s.nonces, key)
		}
	}
	key := machineID + ":" + nonce
	if expiresAt, exists := s.nonces[key]; exists && now.Before(expiresAt) {
		return false
	}
	s.nonces[key] = now.Add(agentV2NonceTTL)
	return true
}
