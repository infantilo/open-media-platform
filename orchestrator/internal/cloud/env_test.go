package cloud

import "testing"

type countOne int

func (c countOne) CountOnHost(string) int { return int(c) }

// Ein Host, auf dem nur ein Job rechnet (keine Node-Instanz), darf nicht als leer gelten.
func TestHostsEnvCountsJobs(t *testing.T) {
	e := HostsEnv{Instances: countOne(0), Jobs: func(string) int { return 2 }}
	if n, err := e.InstanceCount("h"); err != nil || n != 2 {
		t.Fatalf("InstanceCount = %d, %v; want 2", n, err)
	}
	e.Jobs = nil
	if n, _ := e.InstanceCount("h"); n != 0 {
		t.Fatalf("InstanceCount = %d; want 0", n)
	}
}
