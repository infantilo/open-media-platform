package slots

// Defs ist die Tabelle der Plätze (feste Daten der Plattform). Neue Plätze kommen hier hinzu; der Sammler ändert sich dafür nicht.
//
// Home.Order: relative Reihenfolge der Dienst-Kacheln untereinander (entspricht der Registrierungsreihenfolge der Module: Intercom,
// MCR, News Cut). Die Shell ordnet nur die Plätze untereinander; Kacheln anderer Module behalten ihre Stelle.
func Defs() []Def {
	both := func(de, en string) map[string]string { return map[string]string{"de": de, "en": en} }
	v1 := func(required bool) ProfileDef { return ProfileDef{Version: 1, Required: required} }
	return []Def{
		{
			Type: "intercom", Kind: KindService, Label: both("Intercom", "Intercom"), Icon: "headset",
			Home:      &Home{Section: "tools", Order: 10},
			TileNeeds: []string{"intercom.use", "intercom.admin"},
			Profiles: map[string]ProfileDef{
				"basis": v1(true), "deck": v1(false), "guest": v1(false), "event-return": v1(false), "event-links": v1(false), "notice": v1(false), "settings": v1(false),
			},
			Roles: map[string][]string{
				"basis":        {"panels", "status"},
				"deck":         {"deck.state", "deck.command"},
				"guest":        {"channels", "guest.create", "guest.revoke"},
				"event-return": {"event.return.create", "event.return.delete"},
				"event-links":  {"event.links.set", "event.links.delete"},
				"notice":       {"panel.notice"},
				"settings":     {"settings.apply"},
			},
			Settings: []Field{{
				Key: "guest_max_minutes", Type: "integer", Min: Num(5), Max: Num(10080), Default: 10080.0,
				Label: both("Gast-Zugang höchstens (Minuten)", "Guest access at most (minutes)"),
			}},
			// event-links@2 (Bedarf): setzen, abfragen, zurücknehmen.
			RolesV2: map[string][]string{"event-links": {"event.demand.put", "event.demand.get", "event.demand.delete"}},
		},
		{
			// Dateiprüfung (QC) im Eingang: Anbieter Nr. 0 ist das Modul `review` (CONTRACT-QC.md §1). Keine Kachel.
			Type: "qc", Kind: KindService, Label: both("Dateiprüfung (QC)", "File QC"), NoTile: true,
			Profiles: map[string]ProfileDef{"file": v1(true)},
			Roles:    map[string][]string{"file": {"qc.start", "qc.status", "qc.cancel"}},
		},
		{
			Type: "newscut", Kind: KindService, Label: both("News Cut", "News Cut"), Icon: "scissors",
			Home: &Home{Section: "tools", Order: 30}, TileNeeds: []string{"newscut.*"},
			Profiles: map[string]ProfileDef{"basis": v1(true)},
		},
		{
			// Grafiken aus Vorlagen für den Schnitt (CONTRACT-GRAPHICS.md). Der Dienst `newscut` zeichnet selbst (Chromium im Dienst, Einstellung per Umgebung OMP_NEWSCUT_GFX_*);
			// der externe Render-Dienst wird hier eingerichtet: Adresse und Token (Geheimnis, nie im Browser). Keine Kachel.
			Type: "graphics", Kind: KindService, Label: both("Grafik-Renderer", "Graphics renderer"), NoTile: true,
			Profiles: map[string]ProfileDef{"basis": v1(true)},
			Settings: []Field{
				{Key: "renderer_url", Type: "string", Format: "uri", Default: "",
					Label: both("Adresse des Render-Dienstes (leer = aus)", "Render service address (empty = off)")},
				{Key: "renderer_token", Type: "string", Secret: true,
					Label: both("Token des Render-Dienstes", "Render service token")},
				{Key: "default_provider", Type: "string", Enum: []string{"builtin", "renderer"}, Default: "builtin",
					Label: both("Vorlagen mit Code zeichnet", "Templates with code are drawn by")},
			},
		},
		{
			Type: "mcr", Kind: KindService, Label: both("Hauptkontrollraum", "Master control room"), Icon: "control-room",
			Home: &Home{Section: "tools", Order: 20}, TileNeeds: []string{"mcr.*"},
			Profiles: map[string]ProfileDef{"basis": v1(true)},
		},
		{
			Type: "normalizer", Kind: KindNode, Label: both("Normalizer", "Normalizer"), DefaultNode: "omp-normalizer",
			Profiles: map[string]ProfileDef{"format": v1(true), "colour": v1(false)}, Ports: videoAudioDataPorts(),
		},
		{
			Type: "converter", Kind: KindNode, Label: both("Up-/Down-Converter", "Up/down converter"), Inline: true,
			Profiles: map[string]ProfileDef{"format": v1(true), "colour": v1(false)}, Ports: videoAudioDataPorts(),
		},
		{
			Type: "avdelay", Kind: KindNode, Label: both("A/V-Delay", "A/V delay"), DefaultNode: "omp-avdelay", Inline: true,
			Profiles: map[string]ProfileDef{"lipsync": v1(true)}, Ports: videoAudioDataPorts(),
		},
		{
			// Sendeverzögerung des Programmtons (Radio): andere Funktion als der A/V-Delay (Lippensynchronität). Kein MCR-Platz; Workflows und die
			// Radio-Oberfläche nutzen den Node. Pflichtaktion `dump` (Betriebssicherheit im Sender).
			Type: "audiodelay", Kind: KindNode, Label: both("Sendeverzögerung (Audio)", "Broadcast delay (audio)"), DefaultNode: "omp-audio-delay",
			Profiles: map[string]ProfileDef{"broadcast-delay": v1(true)},
			Ports:    map[string]PortDef{"audio-in": {Dir: "receiver", Format: "audio"}, "emergency-in": {Dir: "receiver", Format: "audio"}, "audio-out": {Dir: "sender", Format: "audio"}},
		},
		{
			// Signalprüfung je Leitung im MCR (Messgerät); Befunde laufen als Alarme in den globalen Alarmweg (CONTRACT-QC.md §2).
			Type: "monitor", Kind: KindNode, Label: both("Überwachung (Signalprüfung)", "Monitoring (signal check)"), DefaultNode: "omp-scope",
			Profiles: map[string]ProfileDef{"qc-live": v1(true)}, Ports: map[string]PortDef{"video-in": {Dir: "receiver", Format: "video"}, "audio-in": {Dir: "receiver", Format: "audio"}},
		},
		{
			// Multiviewer-Wand je Event.
			Type: "multiviewer", Kind: KindNode, Label: both("Multiviewer", "Multiviewer"), DefaultNode: "omp-multiviewer-custom",
			Profiles: map[string]ProfileDef{"multiviewer": v1(true)}, Ports: map[string]PortDef{"video-in": {Dir: "receiver", Format: "video", Multi: true}},
		},
		{
			Type: "splitter", Kind: KindNode, Label: both("Ton-Teiler", "Audio splitter"), DefaultNode: "omp-audio-split",
			Profiles: map[string]ProfileDef{"audio-split": v1(true)},
			Ports:    map[string]PortDef{"audio-in": {Dir: "receiver", Format: "audio"}, "audio-out": {Dir: "sender", Format: "audio", Multi: true}},
		},
		{
			Type: "matrix", Kind: KindNode, Label: both("Ton-Matrix", "Audio matrix"), DefaultNode: "omp-audio-matrix",
			Profiles: map[string]ProfileDef{"audio-matrix": v1(true)},
			Ports:    map[string]PortDef{"audio-in": {Dir: "receiver", Format: "audio"}, "audio-out": {Dir: "sender", Format: "audio", Multi: true}},
		},
	}
}

func videoAudioDataPorts() map[string]PortDef {
	return map[string]PortDef{
		"video-in": {Dir: "receiver", Format: "video"}, "video-out": {Dir: "sender", Format: "video"},
		"audio-in": {Dir: "receiver", Format: "audio"}, "audio-out": {Dir: "sender", Format: "audio"},
		"data-in": {Dir: "receiver", Format: "data"}, "data-out": {Dir: "sender", Format: "data"},
	}
}
