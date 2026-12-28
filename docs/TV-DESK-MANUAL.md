# TV multi-channel desk — user manual

This manual covers the workflow **TEST Mehrkanal**: one person looks after **three playout channels** (Mehrkanal A, B, C)
with playlist automation, video mixer and audio mixer. General topics are in the [user manual](USER-MANUAL.md). German
version: [HANDBUCH-FERNSEHPLATZ.md](HANDBUCH-FERNSEHPLATZ.md).

Contents:
1. [What belongs to the desk](#1-what-belongs-to-the-desk)
2. [Sign in and open the desk](#2-sign-in-and-open-the-desk)
3. [Multi-channel overview](#3-multi-channel-overview)
4. [The playlist of a channel](#4-the-playlist-of-a-channel)
5. [Video mixer](#5-video-mixer)
6. [Audio mixer](#6-audio-mixer)
7. [Procedures](#7-procedures)
8. [If something does not work](#8-if-something-does-not-work)
9. [For engineering](#9-for-engineering)

---

## 1. What belongs to the desk

Per channel (A, B, C):

| Role | Task |
|---|---|
| `channel-x` | playout automation: playlist, transmission control |
| `channel-x-player-1`, `-2` | two players in turn (current and next event) |
| `channel-x-mixer` | video mixer of the channel |
| `channel-x-audio` | audio mixer of the channel |

Plus **one** multi-channel desk (`multichannel-desk`) with the overview of all three channels. It is the main tool; the
other windows are for intervening.

## 2. Sign in and open the desk

After signing in, choose the tile of the workflow on the start page. The windows only appear while the workflow runs, and
only for roles you may operate.

![Desk with channel A: overview at the top, video and audio mixer below, playout automation on the right](screenshots/platz-tv-konsole-en.png)

With all three channels the lower windows are narrow — **□ in the window header makes a window full screen**, a second click
restores it. The bar at the bottom holds the players (no own control window, but with a preview picture). *⊞ Arrange all*
restores the default arrangement; own arrangements can be saved under *Layouts*. ⧉ moves a window to a second screen.

## 3. Multi-channel overview

![Multi-channel overview with three channels: A is on air, B and C have nothing on air](screenshots/platz-tv-uebersicht-en.png)

### 3.1 Top bar

Tab **Overview** and one tab per channel with a status light and remaining time. **Green** running, **red** stopped or needs
attention, **grey** not connected.

Keyboard: **Alt+←/→** or **Alt+1…9** changes channel, **Alt+0** returns to the overview.

### 3.2 Bar "Multi-channel overview"

| Element | Effect |
|---|---|
| 10 / 30 / 60 min | time window of the timelines |
| All timelines | all channels as tracks on a common clock axis |
| Warnings | highlight events with schedule warnings or failed child events |
| Child events | show graphics, triggers and audio as own tracks |
| Select all / None | select channels for the gang roll |
| Gang roll: Next, Take, Next Live, Hold, Auto | acts on all ticked channels; asks first if more than one |

**Next action** names, across all channels, what has to be done by hand next. Yellow below one minute, red below 15 seconds
or when a channel is already waiting.

### 3.3 Channel card

Title of the current event with a large remaining time, progress bar, the counters **Next live**, **Next manual**, **Next
missing**, the following title, the timeline (red line = now) and below it number of events, remaining playlist time and end.
Red hatched blocks mean that the source of this event is missing. **Edit** opens the full playlist of the channel, **AUTO**
shows the mode.

## 4. The playlist of a channel

![Playlist window of channel A, full screen](screenshots/platz-tv-playout-en.png)

The header shows clock, state (**ON AIR** / **STANDBY**), connection to the player (**CONNECTED** with channel A or B live,
otherwise not connected) and the channel name. Below are five counters: next event, next live event, next fixed event, next
event without source, next manual event (⚙ hides single ones).

Tabs: **On air**, **Carts**, **Triggers & ads**, **Pull list**, **Parallel channel**, **Configuration**.

### 4.1 Transmission control

| Key | Effect |
|---|---|
| **TAKE** | put the prepared event on air |
| **▶▶ Next** | go to the next event at once, also in hold mode |
| **▶ Live** | jump to the next live event (only when one is planned) |
| **■ Stop** | main channel to black at once (the playlist stays); asks first |
| Mode **Auto** / **Hold** | Auto: continues by itself. Hold: waits for Next after each event |

### 4.2 Playlist

Columns: number, title, duration, time, remaining. The running event is green, the prepared one yellow. ✓ means "media
ready", ⇄ stands for an audio assignment.

| Symbol on the left | Effect |
|---|---|
| ＋ | new event |
| 📂 | add media from the library |
| ✓ | check that asset events are ready |
| ▶ (green) | start the selected event now |
| ⎘ ✂ 📋 🗑 | copy (Ctrl+C), cut (Ctrl+X), paste (Ctrl+V), delete (Del) |

Per row: ⠿ drag to reorder, ▶ transmit now, ✎ edit, ✕ remove. The running event cannot be cut.

Above the list: **Search**, **Load …** (replaces the list from a file), **Append …**, **Save** (download the file),
**Timeline** (with child events).

## 5. Video mixer

![Video mixer of channel A: PGM and PST rows, transitions on the right](screenshots/platz-tv-bildmischer-en.png)

The automation switches the mixer by itself. To intervene by hand:

- **PGM** (red) = on air, **PST** (green) = preview. Choose a source in the PST row, then **CUT** (hard) or **AUTO** (with
  transition). **BLK** is black.
- Duration: **6F, 12F, 25F, 50F**. Transition: **MIX**, **V-FD**, **F→C**, **C→F**, **Slide**, **Push**, **Paternoster**.
- **NEXT TRANSITION**: *BKGD* (background), *KEY 1*, *DSK* (graphics).
- **⇄ PGM/PST** swaps, **❄ Freeze** freezes, *PST Monitor / PGM Monitor* show the pictures.
- *Workflow sources automatically*: the sources of the workflow appear by themselves.

At the next event the automation takes over the mixer again.

**Keyboard** (click into the mixer window first): **A…L** = PGM, **Z…M** = PST, **Space** = CUT, **numpad Enter** = AUTO, **Q** = DSK, **1–9** = PiP scenes. Full list and own key map: user manual, “Keyboard operation”.

## 6. Audio mixer

![Audio mixer of channel A: channel strips with "AFV" (audio follows video) and programme bus](screenshots/platz-tv-tonmischer-en.png)

- There are strips for each player (several audio tracks per player). Channels with **AFV** follow the picture: the sound of
  the player on air is open.
- **MUTE** red: channel muted. Channels belonging to other playout channels (B, C) are muted and not part of this programme.
- Faders, PFL, SOLO and the sound processing at the top work as in the
  [audio mixer console](USER-MANUAL.md#10a-audio-mixer-console).

## 7. Procedures

**Start of shift**

1. Check the overview: all channels green, no "Next missing".
2. Load the playlist per channel and check readiness with ✓.
3. Tick the channels → *Take* (gang roll), or **TAKE** per channel.

**During operation**

- Watch "Next action" and the remaining times.
- Live link: check the external source in good time, then *▶ Live* or *Take*.
- Programme change: *Edit* the channel → insert, move or delete events.

**Fault**

1. Nothing on air or wrong picture: **Next** in the playlist window, or ▶ at the correct event.
2. If that does not help: switch the right source with **CUT** on the video mixer.
3. No sound: check MUTE and AFV of the player on air in the audio mixer.
4. Tell engineering and note the time (*Support → What happened?* shows what happened around it).

## 8. If something does not work

| Observation | Check |
|---|---|
| Playlist window reports "not connected" | are both players of the channel running? engineering |
| Timeline red hatched, "Next missing" | medium or source missing |
| Windows stay empty or react slowly | computer overloaded (see 9) |
| No channel cards | rights on the channels are missing |

## 9. For engineering

![Multi-channel workflow in the flow editor: per channel automation, two players, video and audio mixer, plus the overview](screenshots/workflow-tv-mehrkanal.png)

*Three channels in one workflow (flow editor, **Arrange optimally**). No connections are needed: each automation (`channel-a`) controls the roles whose names start with its own (`channel-a-player-1`, `channel-a-mixer`, `channel-a-audio`). A main plus parallel channel is described in the [user manual 5e](USER-MANUAL.md#5e-foreign-playlist-follow-mode-emergency-and-broadcast-release).*


- **Rights:** *operate* on the workflow (role `*`) or on single roles. The multi-channel desk only shows channels the person
  may operate.
- **Computing power:** the full desk is 16 nodes, among them three video mixers and six players. On a VM with 6 GB RAM and no
  GPU it **cannot** be run (load above 40, windows do not load). Running all three channels needs a correspondingly strong
  host or several hosts.
- The pictures in this manual were therefore taken with a reduced setup (channel A complete, B and C automation only).
