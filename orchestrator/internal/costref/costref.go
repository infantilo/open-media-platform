// Package costref reicht durch den Aufrufweg mit, wofür gerade gearbeitet wird: den auslösenden Prozesslauf und eine
// dafür gewählte Kostenstelle. So muss keine Schnittstelle dazwischen die Abrechnung kennen.
package costref

import (
	"context"
	"errors"
	"log/slog"
)

// Ref ist der Bezug eines Vorgangs.
type Ref struct{ ExecutionID, CostCenterID string }

type ctxKey struct{}

// With hängt den Bezug an.
func With(ctx context.Context, r Ref) context.Context { return context.WithValue(ctx, ctxKey{}, r) }

// From liefert den Bezug (leer, wenn keiner gesetzt ist).
func From(ctx context.Context) Ref {
	r, _ := ctx.Value(ctxKey{}).(Ref)
	return r
}

// Book ist die schmale Sicht auf die Abrechnung für Stellen, an denen beim Start eine Nummer gewählt wird.
type Book interface {
	// Check: die Nummer gibt es und sie ist aktiv.
	Check(ctx context.Context, costCenterID string) error
	Assign(ctx context.Context, subjectType, id, costCenterID string) error
}

// ErrUnknown: mitgeschickte Nummer unbekannt, inaktiv, oder es gibt keine Abrechnung.
var ErrUnknown = errors.New("unbekannte oder inaktive Kostenstelle")

// Check prüft eine optionale Nummer; leer ist immer erlaubt.
func Check(ctx context.Context, b Book, costCenterID string) error {
	if costCenterID == "" {
		return nil
	}
	if b == nil || len(costCenterID) > 64 || b.Check(ctx, costCenterID) != nil {
		return ErrUnknown
	}
	return nil
}

// Assign merkt die gewählte Nummer am Träger; ein Fehler darf den schon erfolgten Start nicht rückgängig machen.
func Assign(ctx context.Context, b Book, subjectType, id, costCenterID string) {
	if costCenterID == "" || b == nil {
		return
	}
	if err := b.Assign(ctx, subjectType, id, costCenterID); err != nil {
		slog.Warn("Kostenstelle nicht gespeichert", "type", subjectType, "id", id, "error", err)
	}
}
