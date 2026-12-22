package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/infantilo/openmediaplatform/orchestrator/internal/auth"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/authz"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/httpapi"
	"github.com/infantilo/openmediaplatform/orchestrator/internal/is10"
)

// is10Users meldet Menschen am Authorize-Endpunkt mit denselben Konten (auch Verzeichnis) wie an der Oberfläche an.
type is10Users struct {
	auth  *auth.Service
	authz *authz.Store
}

func (u is10Users) Verify(ctx context.Context, username, password string) (string, is10.Rights, error) {
	token, _, err := u.auth.Login(ctx, username, password)
	if err != nil {
		return "", is10.Rights{}, err
	}
	p, err := u.auth.Authenticate(ctx, token)
	if err != nil {
		return "", is10.Rights{}, err
	}
	var r is10.Rights
	for verb, dst := range map[authz.Verb]*bool{authz.VerbView: &r.Read, authz.VerbOperate: &r.Write, authz.VerbConfigure: &r.Configure} {
		if *dst, err = u.authz.Check(p.Username, "", verb); err != nil {
			return "", is10.Rights{}, err
		}
	}
	return p.Username, r, nil
}

// startIS10 startet den Autorisierungsserver (AMWA IS-10) auf eigenem Listener, wenn OMP_IS10_LISTEN gesetzt ist.
// OMP_IS10_ISSUER ist seine öffentliche Basis-URL; TLS (OMP_IS10_TLS_CERT/_KEY) ist Pflicht, außer mit
// OMP_IS10_INSECURE_HTTP=1 (nur für Tests). Liefert die Verwaltungs-Option, nil = nicht eingeschaltet.
func startIS10(ctx context.Context, database *sql.DB, users is10Users, box *auth.SecretBox) (httpapi.HandlerOption, error) {
	listen := os.Getenv("OMP_IS10_LISTEN")
	if listen == "" {
		return nil, nil
	}
	issuer := strings.TrimRight(os.Getenv("OMP_IS10_ISSUER"), "/")
	cert, key := os.Getenv("OMP_IS10_TLS_CERT"), os.Getenv("OMP_IS10_TLS_KEY")
	insecure := os.Getenv("OMP_IS10_INSECURE_HTTP") == "1"
	switch {
	case issuer == "":
		return nil, errors.New("OMP_IS10_ISSUER is required with OMP_IS10_LISTEN")
	case !insecure && (cert == "" || key == "" || !strings.HasPrefix(issuer, "https://")):
		return nil, fmt.Errorf("IS-10 requires TLS: set OMP_IS10_TLS_CERT, OMP_IS10_TLS_KEY and an https issuer (got %q)", issuer)
	}
	var audience []string
	for _, a := range strings.Split(os.Getenv("OMP_IS10_AUDIENCE"), ",") {
		if a = strings.TrimSpace(a); a != "" {
			audience = append(audience, a)
		}
	}
	server := is10.New(is10.Config{
		Issuer: issuer, Audience: audience, Store: is10.NewPGStore(database), Users: users, Limiter: auth.NewLoginLockout(), Sealer: box,
		Audit: func(subject, event string) { slog.Info("is10", "subject", subject, "event", event) },
	})
	srv := &http.Server{Addr: listen, Handler: httpapi.LimitRequests(server.Handler()), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	go func() {
		var err error
		if insecure {
			err = srv.ListenAndServe()
		} else {
			err = srv.ListenAndServeTLS(cert, key)
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("IS-10 authorization server stopped", "error", err)
		}
	}()
	go func() {
		<-ctx.Done()
		_ = srv.Close()
	}()
	slog.Info("IS-10 authorization server", "listen", listen, "issuer", issuer, "tls", !insecure)
	// Lokal gestartete Nodes erben die Umgebung und prüfen damit Tokens dieses Servers.
	if os.Getenv("OMP_AUTH_ISSUERS") == "" {
		if err := os.Setenv("OMP_AUTH_ISSUERS", issuer); err != nil {
			return nil, err
		}
	}
	return httpapi.WithIS10(server), nil
}
