package telemetry

import (
	"context"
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
