package funcdir

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"strings"

	"github.com/infantilo/openmediaplatform/podmanrun"
)

// PodmanImages führt Images mit dem lokalen Podman. Anmeldungen an privaten Registries kommen aus `podman login` des Dienstbenutzers.
type PodmanImages struct{}

func podman(ctx context.Context, args ...string) error {
	out, err := exec.CommandContext(ctx, podmanrun.Binary, args...).CombinedOutput()
	if err != nil {
		text := strings.TrimSpace(string(out))
		if len(text) > 500 {
			text = "…" + strings.ToValidUTF8(text[len(text)-500:], "")
		}
		return fmt.Errorf("podman %s: %w (%s)", args[0], err, text)
	}
	return nil
}

func (PodmanImages) ID(ref string) (string, bool) {
	id, err := podmanrun.ImageDigest(ref)
	return id, err == nil
}

func (PodmanImages) Pull(ctx context.Context, ref string) error {
	return podman(ctx, "pull", "-q", ref)
}

func (PodmanImages) Load(ctx context.Context, archive string) error {
	return podman(ctx, "load", "-q", "-i", archive)
}

func (PodmanImages) Tag(imageID, name string) error {
	return podman(context.Background(), "tag", strings.TrimPrefix(imageID, "sha256:"), name)
}

func (PodmanImages) Discard(name, imageID string) {
	if err := podmanrun.RemoveImage(name); err != nil {
		slog.Warn("funcdir: image name not removed", "name", name, "error", err)
	}
	if err := podmanrun.RemoveUnnamedImage(imageID); err != nil {
		slog.Warn("funcdir: image not removed", "id", imageID, "error", err)
	}
}
