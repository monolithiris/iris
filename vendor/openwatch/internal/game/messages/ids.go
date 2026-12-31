// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package messages

// Message ids on the game link, named by meaning. Each protocol's ids start at its first id in the protocols table.
const (
	// ClientInInstance (20300 on): server to client (dispatcher 0x7D2000 handles 20300-20322; 20305, 20313, 20314 are stubs, 20316 no-op).
	InstanceID   = 20300 // load this map with this mode
	GameStructID = 20301 // the game struct: the mode, the players and their teams
	OwnEntityID  = 20302 // the player's own entity
	// 20303 (0x7D8870): rebuilds pathdata, empty payload.
	LeaveGameID  = 20304 // 0 = leave for good: the game goes back to the menu
	PongID       = 20306 // answer to a ping
	TimeScaleID  = 20307 // {scale}: the rate of the game's clock, 0 to pause it (Match.Pause)
	PlayerCardID = 20308 // a player's card and the notice flags
	// SystemNoticeID is {+0x78 text GUID, +0x80 bool}: resolves a localized notice into chat (0x7D8100).
	SystemNoticeID = 20309
	// 20310 (0x7D64D0): {+0x78 f32}; when < 0 triggers mode component reset.
	ResumeID = 20311 // {seconds}: a paused game goes on in this many seconds (Match.Pause)
	// StaticCameraID is {key, position, facing, index, f32}: a static camera of the spectator's component (Match.sendStaticCameras)
	StaticCameraID = 20312
	// 20315 (0x7D81C0): local-player mode state update ({+0xA8 i32 localPlayerID, +0xB0 f32}).
	// AFKWarningID is {+0x78 bool active, +0x7C f32 seconds}: triggers 0x02400000000008CC / clears 0x02400000000008CD inactivity countdown (0x7D5E60).
	AFKWarningID = 20317
	// 20318 (0x7D8010), 20319 (0x7D9E20, {+0x78 str, +0xA0 u64}), 20321 (0x7D8AD0, {+0x78 u32, +0x7C bool}), 20322 (0x7D8530, {+0x78 u64}): rare instance state syncs.
	// ServerLogID is {+0x78 string text, +0xA0 bool warn}: writes a diagnostic server log line (0x7D9DB0).
	ServerLogID = 20320
	// ClientOutInstance (21600 on): client to server.
	// InstanceAnswerID is the client's answer to 20300, once a map: {+0x78 its account name, +0xA0 u32, +0xA4..+0xA7 flags,
	// +0xA8 f32, +0xAC u32, +0xB0}; built at 0x7DA870, which the 20300 handler 0x7D9400 calls. A report of the client.
	InstanceAnswerID = 21600

	MapLoadedID   = 21601 // the client loaded the map
	MapReadyID    = 21602 // the client finished loading the map (also counts as loaded)
	HeroOptionsID = 21604 // the player's hero options, at the map's load and on each change
	WheelChoiceID = 21608 // a choice of the communication wheel or one of its hotkeys
	PingID        = 21610
	PauseID       = 21619 // {flag}: the owner's Pause Match, true to pause (Match.Pause)
	// SaveCameraID is {+0x78 u32 index, +0x7C f32 field of view}: a spectator saves its camera at a Static Camera key
	// (STUStatescriptActionSaveCameraBookmark 0x911FC0; Match.SaveCamera). Read in the client: the message's descriptor 0x2CBA558
	// (vtable 0x2603BC0 slot 2, 0x4C6860) holds 0x5474 at +0x1C.
	SaveCameraID  = 21620
	GameMessageID = 21616 // a game message a statescript action sends to the server, such as a hero pick
	// HighlightRequestID is the capture key's request (0xBA0516 -> 0x4C40E0): {+0x78 i32 request id, +0x7C i32, +0x80 f32, +0x84
	// f32, +0x88 i32, +0x8C bool, +0x90 string, +0xB8 entity}; answered by 25018 (reel.Answer)
	HighlightRequestID = 21622
	SettingID          = 21623 // a persisted setting the player changed: {+0x78 u64 value, +0x80 u32 key} (client 0x4c6840)
	MovieCompleteID    = 21630 // end of presentation: {+0x78 local player, +0x80 movie GUID} (RVA 0x905E20)
	// PauseAFKID is {+0x78 f32 15}: sent every 10 s while the client's STUStatescriptStatePauseAFK state runs (its slot 15
	// 0x9D35C0 counts down, 0x9D3630 sends). A report of the client.
	PauseAFKID = 21627
	// ClientInCombat (25000 on): server to client (net_on_combat_dispatch 0x7D1DC0 handles 25000-25010 and aborts on 25011-25018).
	DamageTakenID = 25000 // to the victim: a hit it took, its direction and the material it struck
	HitMessageID  = 25001 // to the shooter: a hit
	// 25002 (0x6C25C0): entity animation/event trigger ({+0x78 entity, +0x84 u32 timestamp}).
	EntityMessageID  = 25003 // posts StateScript game message 0x02400000000008CB with 4 params on target entity (0x6C3190)
	DeathNoticeID    = 25004 // to the dead player: who killed them
	KillNoticeID     = 25005 // to the killer: whom they killed
	OwnViewTurnID    = 25006 // sets local player view orientation quaternion {+0x78 vec4} (0x6C40F0)
	PopupMessageID   = 25007 // to a player: a popup with points and a flame (an On Fire event)
	EntityViewTurnID = 25008 // sets target entity view orientation quaternion {+0x78 vec4} (0x6C4420)
	ViewTurnID       = 25009 // to a player: the view's rotation for the entity it follows, kept until it follows that entity
	// 25010 (0x6C4050): reel/killcam/POTG begin header; 25011 killcam viewpoint, 25012 POTG candidate.
	HighlightHeroPreloadID = 25013 // cosmetic preload for the heroes in a highlight
	HighlightHeroDataID    = 25014 // hero data for a pending highlight
	HighlightPendingID     = 25015 // opens a pending highlight
	HighlightAnswerID      = 25018 // answers the player's HighlightRequestID
	// ClientInVoice (27500 on): server to client (0x7D2400 handles 27500-27501).
	VoiceLineID    = 27500 // a voice line an entity says
	VoiceLineExtID = 27501 // extended voice line queue entry (+0xA8..+0xB9 pitch/priority/flags, 0xB12D60)
	// ClientInStats (25800 on): server to client (net_dispatch_client_in_stats 0x7D22A0 handles 25800-25809; 25806-25809 log debug stat dumps).
	PostGameCardsID   = 25800 // to every player when a match ends: the post-game cards
	MatchSummaryID    = 25801 // to a player at the end of a match: its stats with their medals (the summary)
	HeroSummaryID     = 25802 // to a player after 25801: one hero page of the summary
	CardVoteCountedID = 25803 // to every player: a post-game card has one more vote
	ChatLineID        = 25804 // an entity's chat line: {+0x78 entity, +0x80 text asset} (handler 0xAEB2E0)
	CardVoteRemovedID = 25805 // symmetric decrement (-1) to CardVoteCountedID on a post-game card ({+0x78 entity, +0x80 stat, +0x88 counter}, 0xAEB4F0 -> 0x5FE400)
	// ClientOutStats (25700 on): client to server.
	CardVoteID = 25700 // a vote for a post-game card
	// ClientOutSpectate (42700 on): client to server.
	SpectateOptionsID = 42700 // {+0x78 u32 options, +0x7C u32 set type}: a spectator's options (Match.SpectateOptions)
)
