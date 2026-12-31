// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package ingest

import (
	"encoding/binary"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxDepth = 8

type scalarKind uint8

const (
	kindDefault scalarKind = iota
	kindBool
	kindInt32
	kindFloat32
	kindFloat64
)

type fieldSpec struct {
	name string
	kind scalarKind
	msg  string
	enum map[uint64]string
}

var flowRuleTypes = map[uint64]string{
	0: "SAMPLING",
	1: "PARTICIPATION",
}

var (
	networkMetricSchema = map[uint64]fieldSpec{
		1: {kind: kindFloat32},
		2: {kind: kindFloat32},
		3: {kind: kindFloat32},
		4: {kind: kindFloat32},
	}
	replayWindowSchema = map[uint64]fieldSpec{
		1: {kind: kindFloat32},
		2: {kind: kindFloat32},
		3: {kind: kindBool},
	}
)

// telemetrySchemas holds verified protobuf field names and scalar/message types extracted from client serializers.
// LITE_RUNTIME Standard.* and Pro.Client.* schemas omit unverified field names so tags fall back to decimal numbers
// while preserving bool/int32/float32 types and nested submessage links.
var telemetrySchemas = map[string]map[uint64]fieldSpec{
	"Blizzard.Telemetry.Envelope.FlowInfo": {
		1: {name: "rule_type", enum: flowRuleTypes},
		2: {name: "rate", kind: kindFloat32},
	},
	"Blizzard.Telemetry.Context": {
		1: {name: "program", msg: "Blizzard.Telemetry.Context.ProgramInfo"},
		2: {name: "source_time"},
		3: {name: "time_offset"},
		4: {name: "host", msg: "Blizzard.Telemetry.Context.HostInfo"},
		5: {name: "trace", msg: "Blizzard.Telemetry.Context.TraceInfo"},
		6: {name: "source_id"},
	},
	"Blizzard.Telemetry.Context.ProgramInfo": {
		1:   {name: "id"},
		2:   {name: "name"},
		3:   {name: "version"},
		100: {name: "sdk", msg: "Blizzard.Telemetry.Context.SdkInfo"},
	},
	"Blizzard.Telemetry.Context.SdkInfo": {
		1: {name: "name"},
		2: {name: "version"},
	},
	"Blizzard.Telemetry.Context.TraceInfo": {},
	"Blizzard.Telemetry.Context.HostInfo": {
		1:   {name: "id"},
		3:   {name: "type"},
		100: {name: "tags"},
	},
	"Blizzard.Telemetry.VoiceClient/ChannelJoin": {
		1: {name: "channel_uri"},
		2: {name: "member_uri"},
	},
	"Blizzard.Telemetry.VoiceClient/ChannelLeave": {
		1: {name: "channel_uri"},
		2: {name: "member_uri"},
		3: {name: "status"},
		4: {name: "duration_ms"},
		5: {name: "speaking_count"},
		6: {name: "update_count"},
	},
	"Blizzard.Telemetry.VoiceClient/ProviderError": {
		1: {name: "status", kind: kindInt32},
		2: {name: "message_type"},
	},
	"Blizzard.Telemetry.Telem.Sdk/Statistics": {
		1:  {name: "uptime_ms"},
		20: {name: "requests_succeeded"},
		21: {name: "requests_failed"},
		30: {name: "messages_sent"},
		31: {name: "messages_retried"},
		32: {name: "messages_dropped"},
		33: {name: "max_queue_size_reached"},
		34: {name: "aggregators_created"},
		35: {name: "failed_state_ms"},
		36: {name: "messages_timed_out"},
		37: {name: "messages_flow_controlled"},
		40: {name: "avg_batch_size", kind: kindFloat64},
		42: {name: "min_round_trip_ms", kind: kindFloat64},
		45: {name: "exceeded_1000_round_trip"},
		46: {name: "exceeded_5000_round_trip"},
		47: {name: "exceeded_10000_round_trip"},
		50: {name: "messages_not_batched"},
		60: {name: "opts", msg: "Blizzard.Telemetry.Telem.Sdk.Options"},
	},
	"Blizzard.Telemetry.Telem.Sdk.Options": {
		1: {name: "ingest_url"},
		2: {name: "max_batch_size"},
		3: {name: "min_batch_size"},
		4: {name: "batching_enabled", kind: kindBool},
		6: {name: "metrics_thread_enabled", kind: kindBool},
		7: {name: "batch_timeout"},
		8: {name: "http_timeout"},
	},
	"Blizzard.Telemetry.Standard.Network/ConnectSuccess": {},
	"Blizzard.Telemetry.Standard.Network/ConnectFail":    {},
	"Blizzard.Telemetry.Standard.Network/Disconnect": {
		4: {kind: kindInt32},
	},
	"Blizzard.Telemetry.Standard.Network/TcpQualitySample": {
		100: {kind: kindFloat32},
		111: {msg: "Blizzard.Telemetry.Standard.Network.TcpQualitySample.Metric"},
		114: {msg: "Blizzard.Telemetry.Standard.Network.TcpQualitySample.Metric"},
	},
	"Blizzard.Telemetry.Standard.Network.TcpQualitySample.Metric": networkMetricSchema,
	"Blizzard.Telemetry.Standard.Network/UdpQualitySample": {
		100: {kind: kindFloat32},
		103: {kind: kindFloat32},
		104: {kind: kindFloat32},
		110: {kind: kindFloat32},
		111: {msg: "Blizzard.Telemetry.Standard.Network.UdpQualitySample.Metric"},
		112: {kind: kindFloat32},
		113: {kind: kindFloat32},
		114: {msg: "Blizzard.Telemetry.Standard.Network.UdpQualitySample.Metric"},
	},
	"Blizzard.Telemetry.Standard.Network.UdpQualitySample.Metric": networkMetricSchema,
	"Blizzard.Telemetry.Pro.Client.Authentication/LogonDuration": {
		2: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.MatchmakingQueue/QueueDuration": {
		2: {kind: kindBool},
		4: {kind: kindBool},
		5: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.Engine/ClientSettings": {
		1: {name: "settings", msg: "Blizzard.Telemetry.Pro.Client.Engine.ClientSetting"},
	},
	"Blizzard.Telemetry.Pro.Client.Engine.ClientSetting": {
		1: {name: "name"},
		2: {name: "value"},
	},
	"Blizzard.Telemetry.Pro.Client.Engine/CustomGameBrowserCreateLobby": {
		1: {msg: "Blizzard.Telemetry.Pro.Client.Engine.PlayerIdentity"},
	},
	"Blizzard.Telemetry.Pro.Client.Engine/CustomGameBrowserJoinLobby": {
		2: {msg: "Blizzard.Telemetry.Pro.Client.Engine.PlayerIdentity"},
	},
	"Blizzard.Telemetry.Pro.Client.Engine/DesktopWindowManagerDetection": {
		1: {kind: kindBool},
		4: {kind: kindBool},
		5: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.Engine/GamepadInfo": {
		6:  {kind: kindBool},
		7:  {kind: kindBool},
		9:  {kind: kindFloat32},
		10: {kind: kindFloat32},
	},
	"Blizzard.Telemetry.Pro.Client.Engine/InputClassification": {
		2:  {kind: kindInt32},
		3:  {kind: kindInt32},
		4:  {kind: kindInt32},
		5:  {kind: kindInt32},
		6:  {kind: kindInt32},
		11: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.Engine/InputQuantization": {},
	"Blizzard.Telemetry.Pro.Client.Engine/MovieRecording": {
		1: {msg: "Blizzard.Telemetry.Pro.Client.Engine.MovieRecording.Settings"},
		2: {kind: kindInt32},
	},
	"Blizzard.Telemetry.Pro.Client.Engine.MovieRecording.Settings": {
		1: {kind: kindInt32},
		6: {kind: kindBool},
		7: {kind: kindBool},
		8: {kind: kindBool},
		9: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.Engine/Player": {
		1: {msg: "Blizzard.Telemetry.Pro.Client.Engine.PlayerIdentity"},
	},
	"Blizzard.Telemetry.Pro.Client.Engine.PlayerIdentity": {},
	"Blizzard.Telemetry.Pro.Client.Engine/RenderDeviceLost": {
		6:  {kind: kindInt32},
		7:  {kind: kindInt32},
		8:  {kind: kindInt32},
		9:  {kind: kindInt32},
		10: {kind: kindInt32},
		20: {kind: kindInt32},
		21: {kind: kindInt32},
	},
	"Blizzard.Telemetry.Pro.Client.Engine/UxColorSettings": {},
	"Blizzard.Telemetry.Pro.Client.Engine/GamePerformance": {
		1:  {msg: "Blizzard.Telemetry.Pro.Client.Engine/Player"},
		2:  {msg: "Blizzard.Telemetry.Pro.Client.Engine.GraphicsSettingsData"},
		3:  {msg: "Blizzard.Telemetry.Pro.Client.Engine.MachineData"},
		4:  {msg: "Blizzard.Telemetry.Pro.Client.Engine.GameData"},
		5:  {msg: "Blizzard.Telemetry.Pro.Client.Engine.InstanceIdentity"},
		8:  {kind: kindFloat32},
		9:  {msg: "Blizzard.Telemetry.Pro.Client.Engine.SlowFrameData"},
		10: {msg: "Blizzard.Telemetry.Pro.Client.Engine.HistogramData"},
		11: {msg: "Blizzard.Telemetry.Pro.Client.Engine.HistogramData"},
		12: {msg: "Blizzard.Telemetry.Pro.Client.Engine.HistogramData"},
		13: {msg: "Blizzard.Telemetry.Pro.Client.Engine.HistogramData"},
		14: {msg: "Blizzard.Telemetry.Pro.Client.Engine.HistogramData"},
		15: {msg: "Blizzard.Telemetry.Pro.Client.Engine.HistogramData"},
		16: {msg: "Blizzard.Telemetry.Pro.Client.Engine.HistogramData"},
		17: {msg: "Blizzard.Telemetry.Pro.Client.Engine.HistogramData"},
	},
	"Blizzard.Telemetry.Pro.Client.Engine.GraphicsSettingsData": {
		1:  {kind: kindInt32},
		4:  {kind: kindFloat32},
		8:  {kind: kindFloat32},
		9:  {kind: kindFloat32},
		10: {kind: kindBool},
		11: {kind: kindBool},
		12: {kind: kindBool},
		13: {kind: kindBool},
		15: {kind: kindBool},
		16: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.Engine.MachineData": {
		9: {kind: kindInt32},
	},
	"Blizzard.Telemetry.Pro.Client.Engine.GameData":         {},
	"Blizzard.Telemetry.Pro.Client.Engine.InstanceIdentity": {},
	"Blizzard.Telemetry.Pro.Client.Engine.SlowFrameData":    {},
	"Blizzard.Telemetry.Pro.Client.Engine.HistogramData": {
		1: {kind: kindFloat32},
		2: {kind: kindFloat32},
		3: {kind: kindFloat32},
		4: {kind: kindFloat32},
		5: {kind: kindFloat32},
	},
	"Blizzard.Telemetry.Pro.Client.Engine/SystemSpecifications": {
		1: {msg: "Blizzard.Telemetry.Pro.Client.Engine/Player"},
		2: {msg: "Blizzard.Telemetry.Pro.Client.Engine.CPUData"},
		3: {msg: "Blizzard.Telemetry.Pro.Client.Engine.GFXDeviceData"},
		4: {msg: "Blizzard.Telemetry.Pro.Client.Engine.DriveData"},
		5: {msg: "Blizzard.Telemetry.Pro.Client.Engine.DisplayData"},
		6: {msg: "Blizzard.Telemetry.Pro.Client.Engine.MemoryData"},
		7: {msg: "Blizzard.Telemetry.Pro.Client.Engine.PlatformData"},
	},
	"Blizzard.Telemetry.Pro.Client.Engine.CPUData": {
		2: {kind: kindInt32},
		6: {kind: kindFloat32},
	},
	"Blizzard.Telemetry.Pro.Client.Engine.GFXDeviceData": {
		8:  {kind: kindInt32},
		9:  {kind: kindInt32},
		15: {kind: kindInt32},
		16: {kind: kindInt32},
		17: {kind: kindInt32},
	},
	"Blizzard.Telemetry.Pro.Client.Engine.DriveData": {
		9: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.Engine.DisplayData": {
		4: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.Engine.MemoryData": {
		1: {kind: kindFloat32},
		2: {kind: kindInt32},
	},
	"Blizzard.Telemetry.Pro.Client.Engine.PlatformData": {
		2: {kind: kindInt32},
		3: {kind: kindInt32},
	},
	"Blizzard.Telemetry.Pro.Client.Replay/MatchHistoryMatchComment": {
		1: {kind: kindInt32},
		7: {msg: "Blizzard.Telemetry.Pro.Client.Replay.MatchHistoryMatchGame"},
	},
	"Blizzard.Telemetry.Pro.Client.Replay/MatchHistorySavedMatch": {
		1: {kind: kindInt32},
		3: {msg: "Blizzard.Telemetry.Pro.Client.Replay.MatchHistoryMatchGame"},
	},
	"Blizzard.Telemetry.Pro.Client.Replay/MatchHistoryViewReplay": {
		1: {msg: "Blizzard.Telemetry.Pro.Client.Replay.MatchHistoryMatchGame"},
	},
	"Blizzard.Telemetry.Pro.Client.Replay.MatchHistoryMatchGame": {
		9:  {kind: kindInt32},
		10: {kind: kindBool},
		11: {kind: kindBool},
		12: {kind: kindBool},
		13: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.Replay/ReplayCameraView": {
		1: {kind: kindInt32},
		3: {kind: kindFloat32},
		4: {kind: kindFloat32},
		6: {kind: kindFloat32},
	},
	"Blizzard.Telemetry.Pro.Client.Replay/ReplayChangeSpeed":     replayWindowSchema,
	"Blizzard.Telemetry.Pro.Client.Replay/ReplayControllerError": {},
	"Blizzard.Telemetry.Pro.Client.Replay/ReplayPlay": {
		1: {kind: kindFloat32},
	},
	"Blizzard.Telemetry.Pro.Client.Replay/ReplaySeek":     replayWindowSchema,
	"Blizzard.Telemetry.Pro.Client.Replay/ReplayWatchEnd": replayWindowSchema,
	"Blizzard.Telemetry.Pro.Client.Replay/ReplayWatchStart": {
		1: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.Replay/SharedMatchGameDetails": {
		6:  {kind: kindBool},
		7:  {kind: kindBool},
		8:  {kind: kindBool},
		9:  {kind: kindBool},
		11: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.Replay/SharedMatchGameLinkCreate": {},
	"Blizzard.Telemetry.Pro.Client.Replay/SharedMatchGameLinkLoad": {
		5: {kind: kindInt32},
		6: {kind: kindBool},
		8: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.Replay/SharedMatchGameOperation": {
		1:  {kind: kindInt32},
		2:  {msg: "Blizzard.Telemetry.Pro.Client.Replay/SharedMatchGameLinkCreate"},
		3:  {msg: "Blizzard.Telemetry.Pro.Client.Replay/SharedMatchGameLinkLoad"},
		4:  {msg: "Blizzard.Telemetry.Pro.Client.Replay/SharedMatchGameDetails"},
		9:  {kind: kindInt32},
		10: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.UX/SimpleCheckoutEvent": {
		1: {kind: kindInt32},
	},
	"Blizzard.Telemetry.Pro.Client.UX/UXScreenStatus": {
		3: {kind: kindInt32},
		8: {msg: "Blizzard.Telemetry.Pro.Client.UX.UXPlayerIdentity"},
	},
	"Blizzard.Telemetry.Pro.Client.UX.UXPlayerIdentity": {},
	"Blizzard.Telemetry.Pro.Client.UX/UXWatchMovie":     {},
	"Blizzard.Telemetry.Pro.Client.UX/UXWatchedMovie":   {},
	"Blizzard.Telemetry.Pro.Client.World/HotfixEvent": {
		3: {kind: kindInt32},
		7: {kind: kindInt32},
	},
	"Blizzard.Telemetry.Pro.Client.World/MapHotfixConceptEntryStatus": {
		2: {kind: kindBool},
	},
	"Blizzard.Telemetry.Pro.Client.World/MapHotfixResourceStatus": {},
	"Blizzard.Telemetry.Pro.Client.World/MapResourceStatus":       {},
	"Blizzard.Telemetry.Pro.Client.World/MapHotfixState": {
		3: {msg: "Blizzard.Telemetry.Pro.Client.World/MapHotfixResourceStatus"},
		4: {msg: "Blizzard.Telemetry.Pro.Client.World/MapHotfixConceptEntryStatus"},
	},
	"Blizzard.Telemetry.Pro.Client.World/MapLoadStalled": {
		7:  {kind: kindFloat32},
		10: {kind: kindInt32},
		11: {msg: "Blizzard.Telemetry.Pro.Client.World/MapResourceStatus"},
		14: {kind: kindInt32},
		15: {msg: "Blizzard.Telemetry.Pro.Client.World/MapHotfixState"},
		16: {msg: "Blizzard.Telemetry.Pro.Client.World/MapHotfixState"},
	},
	"Blizzard.Telemetry.Pro.Client.World/MapLoadStateChange": {
		1: {kind: kindInt32},
		4: {kind: kindBool},
	},
}

func messageNamed(schemaName string, p []byte, depth int) map[string]any {
	if len(p) == 0 || depth >= maxDepth {
		return nil
	}
	schema := telemetrySchemas[schemaName]
	out := make(map[string]any)
	for len(p) > 0 {
		tag, n := binary.Uvarint(p)
		if n <= 0 || tag>>3 == 0 {
			return nil
		}
		p = p[n:]
		num := tag >> 3
		spec, hasSpec := schema[num]
		key := strconv.FormatUint(num, 10)
		if hasSpec && spec.name != "" {
			key = spec.name
		}

		var val any
		switch tag & 7 {
		case 0:
			v, m := binary.Uvarint(p)
			if m <= 0 {
				return nil
			}
			p = p[m:]
			val = decodeVarint(spec, hasSpec, v)
		case 1:
			if len(p) < 8 {
				return nil
			}
			v := binary.LittleEndian.Uint64(p[:8])
			p = p[8:]
			if hasSpec && spec.kind == kindFloat64 {
				val = math.Float64frombits(v)
			} else {
				val = v
			}
		case 2:
			size, m := binary.Uvarint(p)
			if m <= 0 || size > uint64(len(p)-m) {
				return nil
			}
			v := p[m : m+int(size)]
			p = p[m+int(size):]
			val = decodeBytes(spec, hasSpec, v, depth)
		case 5:
			if len(p) < 4 {
				return nil
			}
			v := binary.LittleEndian.Uint32(p[:4])
			p = p[4:]
			if hasSpec && spec.kind == kindFloat32 {
				val = math.Float32frombits(v)
			} else {
				val = v
			}
		default:
			return nil
		}
		addField(out, key, val)
	}
	return out
}

func decodeVarint(spec fieldSpec, hasSpec bool, v uint64) any {
	if !hasSpec {
		return v
	}
	if spec.enum != nil {
		if label, ok := spec.enum[v]; ok {
			return label
		}
	}
	switch spec.kind {
	case kindBool:
		return v != 0
	case kindInt32:
		return int32(v)
	default:
		return v
	}
}

func decodeBytes(spec fieldSpec, hasSpec bool, v []byte, depth int) any {
	if hasSpec && spec.msg != "" && depth+1 < maxDepth {
		if len(v) == 0 {
			return map[string]any{}
		}
		if sub := messageNamed(spec.msg, v, depth+1); sub != nil {
			return sub
		}
	}
	if s, ok := text(v); ok {
		return s
	}
	if depth+1 < maxDepth {
		if sub := messageNamed("", v, depth+1); len(sub) > 0 {
			return sub
		}
	}
	return v
}

func addField(out map[string]any, key string, val any) {
	if prev, ok := out[key]; ok {
		if list, ok := prev.([]any); ok {
			out[key] = append(list, val)
		} else {
			out[key] = []any{prev, val}
		}
		return
	}
	out[key] = val
}

func text(p []byte) (string, bool) {
	if !utf8.Valid(p) {
		return "", false
	}
	s := string(p)
	if strings.IndexFunc(s, func(r rune) bool {
		return r < 0x20 && r != '\t' && r != '\n' && r != '\r'
	}) >= 0 {
		return "", false
	}
	return s, true
}
