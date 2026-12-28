package http

import (
	"net/http"

	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/domain"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/owner/internal/usecases"
	apperrors "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/errors"
	httpx "github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/http"
	"github.com/CosmicforgeHealthnet/cosmicforge-realestate/shared/go/ids"
)

type registerRequest struct {
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	DisplayName string `json:"display_name"`
	Locale      string `json:"locale"`
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	var b registerRequest
	if err := decode(w, r, &b); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.svc.Register(r.Context(), usecases.RegisterInput{Email: b.Email, Phone: b.Phone,
		DisplayName: b.DisplayName, Locale: b.Locale}, clientInfo(r))
	write(w, r, http.StatusAccepted, res, err)
}

type otpRequest struct {
	Email string `json:"email"`
	Phone string `json:"phone"`
}

// requestOTP serves both /auth/login and /auth/otp/request.
func (h *Handler) requestOTP(w http.ResponseWriter, r *http.Request) {
	var b otpRequest
	if err := decode(w, r, &b); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.svc.RequestLoginOTP(r.Context(), b.Email, b.Phone)
	write(w, r, http.StatusAccepted, res, err)
}

// passwordGone answers the password routes of earlier versions.
func (h *Handler) passwordGone(w http.ResponseWriter, r *http.Request) {
	httpx.WriteError(w, r, apperrors.New(http.StatusGone, "PASSWORDS_NOT_USED", "Passwords are no longer used. Sign in with a code sent to your email address or phone number."))
}

type codeRequest struct {
	ChallengeID ids.ID `json:"challenge_id"`
	Code        string `json:"code"`
}

func (b codeRequest) validate() error {
	if b.ChallengeID.ValidateV7() != nil || b.Code == "" || len(b.Code) > 32 {
		return apperrors.InvalidRequest("challenge_id (UUIDv7) and code are required.")
	}
	return nil
}

func (h *Handler) verifyOTP(w http.ResponseWriter, r *http.Request) {
	var b codeRequest
	err := decode(w, r, &b)
	if err == nil {
		err = b.validate()
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.svc.VerifyLoginOTP(r.Context(), b.ChallengeID, b.Code, clientInfo(r))
	write(w, r, http.StatusOK, res, err)
}

type mfaRequest struct {
	MFAToken string `json:"mfa_token"`
	Method   string `json:"method"`
	Code     string `json:"code"`
}

func (h *Handler) sendMFA(w http.ResponseWriter, r *http.Request) {
	var b mfaRequest
	if err := decode(w, r, &b); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.svc.SendMFACode(r.Context(), b.MFAToken, b.Method)
	write(w, r, http.StatusAccepted, res, err)
}

func (h *Handler) verifyMFA(w http.ResponseWriter, r *http.Request) {
	var b mfaRequest
	if err := decode(w, r, &b); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if b.Code == "" || len(b.Code) > 32 {
		httpx.WriteError(w, r, apperrors.InvalidRequest("code is required."))
		return
	}
	res, err := h.svc.VerifyMFA(r.Context(), b.MFAToken, b.Method, b.Code, clientInfo(r))
	write(w, r, http.StatusOK, res, err)
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

func (h *Handler) refresh(w http.ResponseWriter, r *http.Request) {
	var b refreshRequest
	if err := decode(w, r, &b); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.svc.Refresh(r.Context(), b.RefreshToken, clientInfo(r))
	write(w, r, http.StatusOK, res, err)
}

func (h *Handler) oauthProviders(w http.ResponseWriter, r *http.Request) {
	httpx.WriteData(w, http.StatusOK, map[string]any{"providers": h.svc.OAuthProviders()})
}

// oauthUnavailable: no OAuth/OIDC adapter is certified or configured, so the
// flow is explicitly unavailable rather than pretending to work.
func (h *Handler) oauthUnavailable(w http.ResponseWriter, r *http.Request) {
	httpx.WriteError(w, r, domain.ErrFeatureUnavailable("OAUTH_PROVIDER_UNAVAILABLE", "This sign-in provider is not available."))
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	write(w, r, http.StatusNoContent, nil, h.svc.Logout(r.Context(), ownerSubject(r), clientInfo(r)))
}

func (h *Handler) logoutAll(w http.ResponseWriter, r *http.Request) {
	n, err := h.svc.LogoutAll(r.Context(), ownerSubject(r), clientInfo(r))
	write(w, r, http.StatusOK, map[string]int64{"revoked_sessions": n}, err)
}

type stepUpRequest struct {
	Method      string `json:"method"`
	Code        string `json:"code"`
	ChallengeID ids.ID `json:"challenge_id"`
}

func (h *Handler) stepUp(w http.ResponseWriter, r *http.Request) {
	var b stepUpRequest
	if err := decode(w, r, &b); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.svc.StepUp(r.Context(), ownerSubject(r), usecases.StepUpInput{Method: b.Method, Code: b.Code, ChallengeID: b.ChallengeID}, clientInfo(r))
	write(w, r, http.StatusOK, res, err)
}

type methodRequest struct {
	Method string `json:"method"`
}

func (h *Handler) stepUpChallenge(w http.ResponseWriter, r *http.Request) {
	var b methodRequest
	if err := decode(w, r, &b); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	res, err := h.svc.StartStepUpCode(r.Context(), ownerSubject(r), b.Method)
	write(w, r, http.StatusAccepted, res, err)
}
