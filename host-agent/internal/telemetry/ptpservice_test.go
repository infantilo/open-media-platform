package telemetry

import (
	"context"
	"os"
	"testing"
)

// Aufbau der Ausgabe nach den Formatzeilen in pmc.c (linuxptp 3.1.1); Werte erfunden.
const pmcOut = "sending: GET PARENT_DATA_SET\n" +
	"\t001122.fffe.334455-0 seq 0 RESPONSE MANAGEMENT PARENT_DATA_SET \n" +
	"\t\tparentPortIdentity                    aabbcc.fffe.ddeeff-1\n" +
	"\t\tgrandmasterPriority1                  128\n" +
	"\t\tgrandmasterIdentity                   AABBCC.fffe.ddeeff\n" +
	"sending: GET PORT_DATA_SET\n" +
	"\t001122.fffe.334455-1 seq 1 RESPONSE MANAGEMENT PORT_DATA_SET \n" +
	"\t\tportIdentity            001122.fffe.334455-1\n" +
	"\t\tportState               SLAVE\n" +
	"sending: GET CURRENT_DATA_SET\n" +
	"\t001122.fffe.334455-0 seq 2 RESPONSE MANAGEMENT CURRENT_DATA_SET \n" +
	"\t\tstepsRemoved     1\n" +
	"\t\toffsetFromMaster -42.0\n" +
	"\t\tmeanPathDelay    1250.0\n"

func TestParsePMC(t *testing.T) {
	s := parsePMC(127, pmcOut)
	if s.Error != "" || !s.Synced || s.GMID != "aa-bb-cc-ff-fe-dd-ee-ff" || s.Domain != 127 ||
		s.OffsetNs == nil || *s.OffsetNs != -42 || s.MeanPathDelayNs == nil || *s.MeanPathDelayNs != 1250 {
		t.Fatalf("slave: %+v", s)
	}
	listening := "\tx seq 1 RESPONSE MANAGEMENT PORT_DATA_SET \n\t\tportState LISTENING\n"
	if s := parsePMC(0, listening); s.Error != "" || s.Synced {
		t.Fatalf("listening: %+v", s)
	}
	gm := "\tx seq 1 RESPONSE MANAGEMENT PORT_DATA_SET \n\t\tportState MASTER\n" +
		"\tx seq 2 RESPONSE MANAGEMENT CURRENT_DATA_SET \n\t\tstepsRemoved 0\n"
	if s := parsePMC(0, gm); !s.Synced {
		t.Fatalf("grandmaster: %+v", s)
	}
	if s := parsePMC(0, "sending: GET PARENT_DATA_SET\n"); s.Error != "no-answer" || s.Synced {
		t.Fatalf("keine Antwort: %+v", s)
	}
}

func TestTakePTPServiceWithoutDaemon(t *testing.T) {
	s := TakePTPService(context.Background(), PTPServiceConfig{Socket: t.TempDir() + "/none"})
	if s.Error != "no-answer" && s.Error != "no-pmc" {
		t.Fatalf("%+v", s)
	}
}

// Echte pmc-Ausgaben von linuxptp 3.1.1 (ptp4l, Software-Zeitstempel, zwei Netz-Namespaces über veth, 2026-12-18):
// Master, Slave beim Einrasten (UNCALIBRATED) und eingerasteter Slave.
func TestParsePMCRealOutput(t *testing.T) {
	read := func(n string) PTPServiceSample {
		b, err := os.ReadFile("testdata/" + n)
		if err != nil {
			t.Fatal(err)
		}
		return parsePMC(0, string(b))
	}
	m := read("pmc-master.txt")
	if m.Error != "" || !m.Synced || m.GMID == "" || m.PortStates[0] != "MASTER" {
		t.Errorf("master: %+v", m)
	}
	u := read("pmc-uncalibrated.txt")
	if u.Synced || u.PortStates[0] != "UNCALIBRATED" || u.GMID == "" {
		t.Errorf("uncalibrated: %+v", u)
	}
	s := read("pmc-slave.txt")
	if !s.Synced || s.PortStates[0] != "SLAVE" || s.GMID != m.GMID || s.OffsetNs == nil || s.MeanPathDelayNs == nil || *s.MeanPathDelayNs != 3520 {
		t.Errorf("slave: %+v", s)
	}
}
