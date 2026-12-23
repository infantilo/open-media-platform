package launcher

import "testing"

func TestLaunchSecretSurvivesRestart(t *testing.T) {
	store := newFakeInstanceStore()
	store.data["a"] = Instance{ID: "a", HostID: "h1", Crashed: true}
	secret := func(key string) string {
		l := newWithStore(nil, "", "", store, nil, nil, nil)
		l.SetLaunchSecretKey([]byte(key))
		inst, ok := l.Get("a")
		if !ok {
			t.Fatal("instance not loaded")
		}
		return inst.LaunchSecret
	}
	if s := secret("k"); s == "" || s != secret("k") || s == secret("other") {
		t.Fatalf("secret not stable per key: %q", s)
	}
}
