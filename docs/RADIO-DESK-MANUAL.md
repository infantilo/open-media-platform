# Radio presenter desk — user manual

This manual covers the workflow **Radio-Moderationsplatz** (radio presenter desk): one person presents, runs music and
announcements and listens to the programme. General topics (signing in, roles, workflows) are in the
[user manual](USER-MANUAL.md). German version: [HANDBUCH-RADIOPLATZ.md](HANDBUCH-RADIOPLATZ.md).

Names of roles, channels, announcements and titles in the pictures (for example *Musik*, *Moderation*, *Geisterfahrer*) are
data of the demo workflow, not part of the user interface.

Contents:
1. [What belongs to the desk](#1-what-belongs-to-the-desk)
2. [Signal flow](#2-signal-flow)
3. [Sign in and open the desk](#3-sign-in-and-open-the-desk)
4. [Before the show](#4-before-the-show)
5. [Radio automation](#5-radio-automation)
6. [Presenter mixer](#6-presenter-mixer)
7. [Microphone](#7-microphone)
8. [Monitoring](#8-monitoring)
9. [Red light, cough key, studio logic and GPIO](#9-red-light-cough-key-studio-logic-and-gpio)
10. [Running a show](#10-running-a-show)
11. [If something does not work](#11-if-something-does-not-work)
12. [For engineering: setup and start state](#12-for-engineering-setup-and-start-state)

---

## 1. What belongs to the desk

| Role | Task | Control window |
|---|---|---|
| Radio Automation | show, playlist, transitions, announcements, hotkeys | yes |
| Segue Player | plays music, jingles and speech from files | no (works in the background) |
| Presenter Mixer | audio mix: music and presenter | yes |
| Microphone | microphone via browser or phone | yes (invitation) |
| Audio Monitor | listen to the programme | yes |
| Studio Logic | red light, cough key, studio handover | yes |
| GPIO | buttons, lamps and relays (also as a simulator) | yes |

## 2. Signal flow

```
Radio Automation ──(controls)──▶ Segue Player ──▶ mixer, channel "Musik" ─┐
Microphone (browser/phone) ─────────────────────▶ mixer, channel "Moderation" ─┼─▶ programme bus ──▶ Audio Monitor
Studio Logic ◀──(reads channel state)── mixer                              │
Studio Logic ──▶ GPIO (red light)        cough button ──▶ GPIO ──▶ Studio Logic
```

The desk produces the programme sound. That is not yet "on air": engineering additionally connects the programme bus of the
mixer (output "Presenter Mixer Sender 1") to a transmitter, stream or recorder.

## 3. Sign in and open the desk

Sign in with your operator account. If this is the only desk you may operate, you land directly on the operating screen. If
several workflows are assigned to you, choose the tile **Radio-Moderationsplatz** on the start page. The windows only appear
while the workflow is **running** — engineering starts it (tab *Workflows*).

![Radio desk: automation with playlist on the left, mixer in the middle, monitoring, GPIO, microphone and studio logic on the right](screenshots/platz-radio-konsole-en.png)

**Arranging windows.** Drag a window by its title, resize it at the bottom-right corner. Top right: *Snap*, *Fit*, *Layouts*
(save with 💾) and **⊞ Arrange all**, which restores the default arrangement. In the window header: ⧉ detach into its own
window, ▁ minimise, □ full screen. The arrangement is remembered per browser.

The bar at the bottom brings up nodes without an own control window (Segue Player).

## 4. Before the show

1. **Connect the microphone** (section [7](#7-microphone)) and check the level.
2. **Start monitoring** (section [8](#8-monitoring)). Use headphones — speakers next to an open microphone will howl.
3. **Load the show**: in the automation, tab *Planning* → choose the show → *Load on air*, or *Load* on the tab *On air*.
4. In the mixer: channel **Musik** open (MUTE not red), fader at 0 dB; channel **Moderation** muted until you speak.

## 5. Radio automation

![Radio automation full screen: announcements, tabs, clock, playlist, control keys, hotkeys and the player cards M1/M2](screenshots/platz-radio-automation-en.png)

### 5.1 Header

| Field | Meaning |
|---|---|
| State | empty, loaded, *running* |
| Segue player (target) | which player plays — do not change |
| Lead time (s) | how far ahead items are sent to the player (default 30 s) |
| Load automatically and start at show start | loads an approved show by itself and starts it at air time |
| Lead (min) | how many minutes before air time it is loaded |

### 5.2 Announcements (traffic, danger, news)

The announcement keys are at the top, for example **Geisterfahrer** (wrong-way driver), **Verkehrsmeldung** (traffic) and
**Nachrichten** (news).

- Choose when: **Now**, **At the next end of music** or **At** a time of day. Danger announcements always start at once and
  push other announcements aside.
- On the right you see whether an announcement is running or scheduled. **End** finishes it regularly, **Abort** returns to
  the programme at once.
- **Edit announcements** sets jingle, source, maximum duration, ducking of the programme and the way back for each one. If a
  jingle is missing, the announcement starts without it.

### 5.3 Tabs

| Tab | Content |
|---|---|
| On air | the running show (this section) |
| Planning | weekly plan, create, approve and load shows |
| Playlist | the playlist as a table with markers and levels |
| Transitions | fades between titles, transition editor |
| Presenter | presenter cards and notes |
| Log | what was actually broadcast |

The other tabs are described with pictures in the user manual
([radio: broadcast delay, automation, studio and loudness](USER-MANUAL.md#5e-2-radio-broadcast-delay-automation-studio-and-loudness)).

### 5.4 Playlist

Each row shows start time, type (♪ jingle, ♬ title, 🎙 speech), title, file, the markers **Intro** and **Outro** (segue
point) and the duration.

| Colour / status | Meaning |
|---|---|
| red, "playing" | on now |
| green, "ready" | comes next |
| dimmed, "played" | already broadcast |

*Intro* is the time during which you can talk over the start of a title before the vocals begin. At the *Outro* the next
title starts.

### 5.5 Control keys

| Key | Effect |
|---|---|
| **Start** | play the playlist from now |
| **Stop** | end playback (with a short fade) |
| **Load** | load a show into the automation (only while nothing runs) |
| Cue, Reset, Transition | prepare, reset, transition by hand |
| Navigator, Edit, Planning | helper windows for playlist and shows |
| Presenter, Teleprompter, Log | presenter text, scrolling text, broadcast items |

**PFL** (right): click a playlist row to pre-listen to it on its own.

### 5.6 Hotkeys

Freely assignable instant keys for jingles, teasers or effects. One click plays at once through the player, in addition to
the playlist. *Edit* adds new keys (64 at most).

### 5.7 Player cards M1 and M2

Two cards at the bottom show the current and the next title with remaining time and waveform; **"Next in …"** between them
counts down to the next start.

## 6. Presenter mixer

![Presenter mixer: settings of the selected channel at the top, channel strips and programme bus below](screenshots/platz-radio-mischer-en.png)

- **Bottom**: one strip each for **Musik** (from the Segue Player) and **Moderation** (microphone), **MASTER** on the right.
- **MUTE** red = channel muted. Open the channel *Moderation* to speak, close it afterwards.
- **Fader**: drag; double click = 0 dB. **SOLO** or **PFL** pre-listens to one channel (see section [8](#8-monitoring)).
- **Top**: settings of the selected channel: source, trim, gate and compressor, equaliser, sends. Nothing needs to be
  changed for a normal show.
- **LIM** is the limiter on the programme bus.

A channel **without a source** plays a test tone. If such a channel appears after a change, mute or remove it.

## 7. Microphone

![Microphone: base address, create an invitation](screenshots/platz-radio-mikrofon-en.png)

1. In the window **Microphone**, optionally enter a label and choose **+ New invitation**.
2. Open the link shown, or scan the QR code with the phone.
3. The first time, accept the certificate warning (the certificate is self-generated).
4. Allow microphone (and camera), then **Connect**.

Without a valid invitation the microphone accepts no connection. An invitation can be revoked at any time. The **base URL**
must be reachable from the phone; engineering changes it in this field if it is wrong.

## 8. Monitoring

![Audio Monitor: choose a source, start monitoring, volume, quick select and channel mode](screenshots/platz-radio-monitor-en.png)

1. **▶ Start monitoring** — browsers only play sound after a click.
2. Set the volume with the knob. The sound keeps playing when you leave the window.
3. Preset is the **programme bus** (*Presenter Mixer Sender 1*). To pre-listen single channels with PFL/SOLO, choose the
   source **Presenter Mixer Monitor**.
4. *Quick select → Assign* puts frequently used sources on keys. *Channels* switches stereo, mono, left only, right only.

## 9. Red light, cough key, studio logic and GPIO

![Studio logic: microphone group "Moderator" with on-air lamp and cough key, studio handover below](screenshots/platz-radio-logik-en.png)

- The group **Moderator** watches the microphone channel. While it is open the lamp is lit and output 1 (red light) is
  switched; while it is closed it reads "closed".
- **Cough (hold)**: the microphone is muted while you hold the key. Releasing reopens it. Without a release the mute ends
  after the maximum duration (15 s). A button on input 1 does the same.
- **Studio handover**: only when several studios are set up (*Offer* → *Accept*).
- The window **GPIO** shows inputs and outputs. Without connected hardware, buttons can be simulated there.

## 10. Running a show

1. Connect the microphone, start monitoring.
2. Load the show, **Start** (or automatic start at air time).
3. Before talking: watch the countdown and the *Intro* of the next row.
4. Open channel **Moderation** → speak → close. The music keeps running; lower the *Musik* fader if needed.
5. Cough: hold *Cough*.
6. Traffic or danger announcement: announcement key, then *End*.
7. End of show: **Stop**, close the microphone.

## 11. If something does not work

| Observation | Check |
|---|---|
| No sound in the headphones | *Start monitoring* pressed? Right source in the monitor? Volume? |
| Music runs in the automation but not in the mixer | channel *Musik*: MUTE, fader, source *Programm* |
| Microphone silent | phone connected? channel *Moderation* open? cough key pressed? |
| Test tone on air | a channel without source is open → mute it |
| Playlist empty | load a show (section 4) |
| Windows missing or small | *⊞ Arrange all*; is the workflow running? rights? |
| Sound crackles or stutters | computer overloaded → tell engineering |

## 12. For engineering: setup and start state

![The radio desk workflow in the flow editor: seven roles, presenter mixer → audio monitor connected](screenshots/workflow-radio.png)

*Setup in the flow editor (open the workflow, **Arrange optimally**): one tile per role with name and node type. Add roles from the catalog on the left, drag output to input, save.*


- **Template:** tab *Workflows* → **Templates…** → “Radio presenter desk”. It contains all roles and
  the connection mixer → Audio Monitor.
- **Channels:** at start the mixer creates one channel for the Segue Player (open) and one for the microphone (muted). Which
  audio-only roles it creates by itself is set by the role setting `OMP_AUDIO_MIXER_AUTO_AUDIO_ROLES`.
- **Studio logic:** assign the microphone group to the microphone channel (internally `ch2` on the running desk).
- **Rights:** *Administration → role bindings*: account, workflow "Radio-Moderationsplatz", role `*`, right *operate*.
- **Start state:** if the running workflow is saved in the Flow Editor with **save into the workflow**, the desk will always
  start with exactly that state (channels, loaded show, hotkeys). Changes made during a show are then discarded after a
  stop/start.
- The demo show is the template "Demo-Morgensendung" under *Planning*; the audio files are in `data/media/radio-demo`.
