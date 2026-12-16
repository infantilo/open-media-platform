package podmanrun

import "testing"

func TestApplyDomainEnvTargetDefault(t *testing.T) {
	t.Setenv("OMP_MXL_DOMAIN", t.TempDir()+"/omp-mxl")
	want := MxlDomainPath()
	env := map[string]string{DomainNameKey: "studio", TargetDomainNameKey: "default"}
	ApplyDomainEnv(env)
	if env["OMP_MXL_TARGET_DOMAIN"] != want || env["OMP_MXL_DOMAIN"] != want+"-studio" {
		t.Fatalf("env = %v, default = %s", env, want)
	}
}
