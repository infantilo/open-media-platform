package httpapi

// Dienstzugänge (externe Systeme): Schranke und Verwaltung. Ein Token „ompsv_…“ erreicht ausschließlich die Routen in
// serviceRoutes, nur mit der passenden Freigabe und nur für seine Kanäle. Alles andere ist gesperrt — auch Routen, die neu
// hinzukommen. Ist die Anfrage zugelassen, entfallen die Rollenprüfungen der Route (die Freigabe ersetzt sie).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/agentaccess"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/serviceaccess"
)

type serviceRoute struct {
	scope string
	// channel: Pfad-Parameter mit der Kanal-ID; leer = Route ohne Kanalbezug.
	channel string
}

// serviceRoutes ist die Freigabeliste.
var serviceRoutes = map[string]serviceRoute{
	"GET /api/v1/playout/channels/{id}":           {serviceaccess.ScheduleRead, "id"},
	"GET /api/v1/playout/channels/{id}/as-run":    {serviceaccess.AsRunRead, "id"},
	"GET /api/v1/playout/channels/{id}/pull-list": {serviceaccess.AsRunRead, "id"},
	"GET /api/v1/openapi.json":                    {},

	"PUT /api/v1/playout/channels/{id}/feed/parts/{part}":                {serviceaccess.ScheduleWrite, "id"},
	"DELETE /api/v1/playout/channels/{id}/feed/parts/{part}":             {serviceaccess.ScheduleWrite, "id"},
	"GET /api/v1/playout/channels/{id}/feed/parts":                       {serviceaccess.ScheduleRead, "id"},
	"GET /api/v1/playout/channels/{id}/feed/parts/{part}":                {serviceaccess.ScheduleRead, "id"},
	"GET /api/v1/playout/channels/{id}/feed/blocks":                      {serviceaccess.AdsWrite, "id"},
	"PUT /api/v1/playout/channels/{id}/feed/blocks/{key}/replacement":    {serviceaccess.AdsWrite, "id"},
	"DELETE /api/v1/playout/channels/{id}/feed/blocks/{key}/replacement": {serviceaccess.AdsWrite, "id"},
	"PUT /api/v1/playout/channels/{id}/feed/events/{key}/replacement":    {serviceaccess.AdsWrite, "id"},
	"DELETE /api/v1/playout/channels/{id}/feed/events/{key}/replacement": {serviceaccess.AdsWrite, "id"},
	"PUT /api/v1/media/external/{mediaId}":                               {serviceaccess.MediaWrite, ""},
	"GET /api/v1/media/external/{mediaId}":                               {serviceaccess.MediaWrite, ""},
}

// serviceRateLimit: 120 Anfragen je Minute, kurze Spitzen bis 30.
var serviceRateLimit = agentaccess.Settings{RatePerSecond: 2, Burst: 30, Concurrent: 8}

type ctxServiceAccess struct{}

func serviceAccessFrom(ctx context.Context) (serviceaccess.Access, bool) {
	a, ok := ctx.Value(ctxServiceAccess{}).(serviceaccess.Access)
	return a, ok
}

// WithServiceAccess schaltet die Dienstzugänge frei.
func WithServiceAccess(s *serviceaccess.Store) HandlerOption {
	return func(o *handlerOptions) { o.services = s }
}

func servicePrincipal(a serviceaccess.Access) auth.Principal {
	return auth.Principal{Username: "service:" + a.Name, OrgID: a.OrgID, External: true, Via: "service"}
}

// pathParam liest einen Platzhalter aus dem Pfad passend zum Muster „METHOD /a/{id}/b“.
func pathParam(pattern, path, name string) string {
	_, p, _ := strings.Cut(pattern, " ")
	want, got := strings.Split(p, "/"), strings.Split(path, "/")
	for i, seg := range want {
		if seg == "{"+name+"}" && i < len(got) {
			return got[i]
		}
	}
	return ""
}

func serviceError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": message, "code": code, "details": []any{}})
}

func serviceGate(g *authGate, store *serviceaccess.Store, mux *http.ServeMux, next http.Handler) http.Handler {
	limiter := agentaccess.NewLimiter()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r)
		if !ok || !strings.HasPrefix(token, serviceaccess.TokenPrefix) {
			next.ServeHTTP(w, r)
			return
		}
		if store == nil || !strings.HasPrefix(r.URL.Path, "/api/") {
			serviceError(w, http.StatusUnauthorized, "service.unauthorized", "unauthorized")
			return
		}
		a, err := store.Verify(r.Context(), token, clientIP(r))
		if errors.Is(err, serviceaccess.ErrInvalid) {
			serviceError(w, http.StatusUnauthorized, "service.unauthorized", "unauthorized")
			return
		}
		if err != nil {
			w.Header().Set("Retry-After", "5")
			serviceError(w, http.StatusServiceUnavailable, "service.unavailable", "access could not be checked, retry shortly")
			return
		}
		deny := func(status int, code, message string) {
			g.audit.Log("service:"+a.Name, r.Method, r.URL.Path, "", status)
			serviceError(w, status, code, message)
		}
		_, pattern := mux.Handler(r)
		route, known := serviceRoutes[pattern]
		if !known {
			deny(http.StatusForbidden, "service.route-not-allowed", "this route is not available to service accesses")
			return
		}
		if route.scope != "" && !a.Has(route.scope) {
			deny(http.StatusForbidden, "service.scope-missing", "scope "+route.scope+" required")
			return
		}
		if route.channel != "" && !a.OnChannel(pathParam(pattern, r.URL.Path, route.channel)) {
			deny(http.StatusForbidden, "service.channel-not-allowed", "this channel is not released for this access")
			return
		}
		release, retry, free := limiter.Acquire(a.ID, serviceRateLimit)
		if !free {
			w.Header().Set("Retry-After", strconv.Itoa(retry))
			serviceError(w, http.StatusTooManyRequests, "service.rate-limited", "too many requests")
			return
		}
		defer release()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		mux.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), ctxServiceAccess{}, a)))
		if r.Method != http.MethodGet {
			g.audit.Log("service:"+a.Name, r.Method, r.URL.Path, "", rec.status)
		}
	})
}

// --- Verwaltung (nur Admin mit Cookie-Sitzung) ---

func writeServiceAdminError(w http.ResponseWriter, err error) {
	var in serviceaccess.InputError
	switch {
	case errors.As(err, &in):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": in.Error(), "code": "service.invalid",
			"details": []map[string]string{{"path": in.Field, "code": "invalid", "message": in.Message}}})
	case errors.Is(err, serviceaccess.ErrExists):
		serviceError(w, http.StatusConflict, "service.exists", err.Error())
	case errors.Is(err, serviceaccess.ErrNotFound):
		serviceError(w, http.StatusNotFound, "service.not-found", err.Error())
	default:
		serviceError(w, http.StatusInternalServerError, "service.failed", "request failed")
	}
}

func handleListServiceAccess(s *serviceaccess.Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := s.List(r.Context(), callerOrgID(r))
		if err != nil {
			writeServiceAdminError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"accesses": list, "scopes": serviceaccess.Scopes})
	}
}

func handleCreateServiceAccess(s *serviceaccess.Store, audit DomainAuditLogger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p serviceaccess.Params
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&p); err != nil {
			serviceError(w, http.StatusBadRequest, "service.bad-json", "invalid JSON body")
			return
		}
		a, token, err := s.Create(r.Context(), currentUser(r), callerOrgID(r), p)
		if err != nil {
			writeServiceAdminError(w, err)
			return
		}
		logDomainAudit(audit, currentUser(r), "service_access", a.ID, "created", map[string]any{"name": a.Name, "scopes": a.Scopes, "channels": a.Channels, "expiresAt": a.ExpiresAt})
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{"access": a, "token": token})
	}
}

func handleRotateServiceAccess(s *serviceaccess.Store, audit DomainAuditLogger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, err := s.Rotate(r.Context(), r.PathValue("id"), callerOrgID(r))
		if err != nil {
			writeServiceAdminError(w, err)
			return
		}
		logDomainAudit(audit, currentUser(r), "service_access", r.PathValue("id"), "rotated", nil)
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, map[string]any{"token": token})
	}
}

func handleRevokeServiceAccess(s *serviceaccess.Store, audit DomainAuditLogger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := s.Revoke(r.Context(), r.PathValue("id"), callerOrgID(r)); err != nil {
			writeServiceAdminError(w, err)
			return
		}
		logDomainAudit(audit, currentUser(r), "service_access", r.PathValue("id"), "revoked", nil)
		w.WriteHeader(http.StatusNoContent)
	}
}
