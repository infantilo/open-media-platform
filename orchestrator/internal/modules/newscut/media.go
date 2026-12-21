package newscut

import (
	"github.com/infantilo/openmediaplatform/orchestrator/internal/material"
)

// Quellen und ihre Auflösung liegen im Paket material (Materialschnittstelle der Plattform); hier nur Kurznamen.
type (
	// Source ist schnittfähiges Material.
	Source = material.Source
	// Media löst Quellverweise auf. In Tests durch eine Attrappe ersetzbar.
	Media = material.Media
)

// errNotReady: die Quelle gibt es, sie ist aber noch nicht schnittfähig.
var errNotReady = material.ErrNotReady
