// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Protobuf wire field numbers for login RPC messages.

package protocol

// ProcessId
const (
	ProcessIDLabel = 1 // required uint32 label
	ProcessIDEpoch = 2 // required uint32 epoch
)

// ObjectAddress
const (
	ObjectAddressHost     = 1 // required ProcessId host
	ObjectAddressObjectID = 2 // optional uint64 object_id
)

// ErrorInfo
const (
	ErrorInfoObjectAddress = 1 // required ObjectAddress object_address
	ErrorInfoStatus        = 2 // required uint32 status
	ErrorInfoServiceHash   = 3 // required uint32 service_hash
	ErrorInfoMethodID      = 4 // required uint32 method_id
)

// FanoutTarget
const (
	FanoutTargetClientID = 1 // optional string client_id
	FanoutTargetKey      = 2 // optional bytes key
	FanoutTargetObjectID = 3 // optional uint64 object_id
)

// Header
const (
	HeaderServiceID            = 1  // required uint32 service_id
	HeaderMethodID             = 2  // optional uint32 method_id
	HeaderToken                = 3  // required uint32 token
	HeaderObjectID             = 4  // optional uint64 object_id
	HeaderSize                 = 5  // optional uint32 size
	HeaderStatus               = 6  // optional uint32 status
	HeaderError                = 7  // repeated ErrorInfo error
	HeaderTimeout              = 8  // optional uint64 timeout
	HeaderIsResponse           = 9  // optional bool is_response
	HeaderForwardTargets       = 10 // repeated ProcessId forward_targets
	HeaderServiceHash          = 11 // optional fixed32 service_hash
	HeaderClientID             = 13 // optional string client_id
	HeaderFanoutTarget         = 14 // repeated FanoutTarget fanout_target
	HeaderClientIDFanoutTarget = 15 // repeated string client_id_fanout_target
	HeaderClientRecord         = 16 // optional bytes client_record
	HeaderOriginalSender       = 17 // optional bytes original_sender
	HeaderSenderToken          = 18 // optional uint32 sender_token
	HeaderRouterLabel          = 19 // optional uint32 router_label
	HeaderErrorReason          = 20 // optional string error_reason
)

// BoundService
const (
	BoundServiceHash = 1 // required fixed32 hash
	BoundServiceID   = 2 // required uint32 id
)

// BindRequest
const (
	BindRequestDeprecatedImportedServiceHash = 1 // repeated fixed32 deprecated_imported_service_hash
	BindRequestDeprecatedExportedService     = 2 // repeated BoundService deprecated_exported_service
	BindRequestExportedService               = 3 // repeated BoundService exported_service
	BindRequestImportedService               = 4 // repeated BoundService imported_service
)

// BindResponse
const (
	BindResponseImportedServiceID = 1 // repeated uint32 imported_service_id
)

// ClientSdkVersionInfo
const (
	ClientSDKVersionInfoSDKName         = 1 // optional string sdk_name
	ClientSDKVersionInfoSDKVersion      = 2 // optional SemanticVersion sdk_version
	ClientSDKVersionInfoProtocolVersion = 3 // optional SemanticVersion protocol_version
)

// ConnectRequest
const (
	ConnectRequestClientID       = 1 // optional ProcessId client_id
	ConnectRequestBindRequest    = 2 // optional BindRequest bind_request
	ConnectRequestUseBindlessRPC = 3 // optional bool use_bindless_rpc
	ConnectRequestMeteringLevel  = 4 // optional MeteringLevel metering_level
	ConnectRequestClientSDKInfo  = 5 // optional ClientSdkVersionInfo client_sdk_info
)

// ConnectResponse
const (
	ConnectResponseServerID                 = 1 // required ProcessId server_id
	ConnectResponseClientID                 = 2 // optional ProcessId client_id
	ConnectResponseBindResult               = 3 // optional uint32 bind_result
	ConnectResponseBindResponse             = 4 // optional BindResponse bind_response
	ConnectResponseContentHandleArray       = 5 // optional ConnectionMeteringContentHandles content_handle_array
	ConnectResponseServerTime               = 6 // optional uint64 server_time
	ConnectResponseUseBindlessRPC           = 7 // optional bool use_bindless_rpc
	ConnectResponseBinaryContentHandleArray = 8 // optional ConnectionMeteringContentHandles binary_content_handle_array
	ConnectResponseCiid                     = 9 // optional string ciid
)

// DisconnectNotification
const (
	DisconnectNotificationErrorCode = 1 // required uint32 error_code
	DisconnectNotificationReason    = 2 // optional string reason
)

// SemanticVersion
const (
	SemanticVersionMajorVersion  = 1 // optional uint32 major_version
	SemanticVersionMinorVersion  = 2 // optional uint32 minor_version
	SemanticVersionPatchVersion  = 3 // optional uint32 patch_version
	SemanticVersionVersionString = 4 // optional string version_string
)

// LogonRequest
const (
	LogonRequestProgram                      = 1  // optional string program
	LogonRequestPlatform                     = 2  // optional string platform
	LogonRequestLocale                       = 3  // optional string locale
	LogonRequestEmail                        = 4  // optional string email
	LogonRequestVersion                      = 5  // optional string version
	LogonRequestApplicationVersion           = 6  // optional int32 application_version
	LogonRequestPublicComputer               = 7  // optional bool public_computer
	LogonRequestAllowLogonQueueNotifications = 10 // optional bool allow_logon_queue_notifications
	LogonRequestCachedWebCredentials         = 12 // optional bytes cached_web_credentials
	LogonRequestUserAgent                    = 14 // optional string user_agent
	LogonRequestDeviceID                     = 15 // optional string device_id
	LogonRequestPhoneNumber                  = 16 // optional string phone_number
)

// LogonResult
const (
	LogonResultErrorCode       = 1  // required uint32 error_code
	LogonResultAccountID       = 2  // optional EntityId account_id
	LogonResultGameAccountID   = 3  // repeated EntityId game_account_id
	LogonResultEmail           = 4  // optional string email
	LogonResultAvailableRegion = 5  // repeated uint32 available_region
	LogonResultConnectedRegion = 6  // optional uint32 connected_region
	LogonResultBattleTag       = 7  // optional string battle_tag
	LogonResultGeoipCountry    = 8  // optional string geoip_country
	LogonResultSessionKey      = 9  // optional bytes session_key
	LogonResultRestrictedMode  = 10 // optional bool restricted_mode
	LogonResultClientID        = 11 // optional string client_id
)

// LogonQueueUpdateRequest
const (
	LogonQueueUpdateRequestPosition          = 1 // required uint32 position
	LogonQueueUpdateRequestEstimatedTime     = 2 // required uint64 estimated_time
	LogonQueueUpdateRequestEtaDeviationInSec = 3 // required uint64 eta_deviation_in_sec
)

// GenerateWebCredentialsRequest
const (
	GenerateWebCredentialsRequestProgram = 1 // optional fixed32 program
)

// GenerateWebCredentialsResponse
const (
	GenerateWebCredentialsResponseWebCredentials = 1 // optional bytes web_credentials
)

// EntityId
const (
	EntityIDHigh = 1 // required fixed64 high
	EntityIDLow  = 2 // required fixed64 low
)

// Variant (v1)
const (
	VariantV1BoolValue     = 2  // optional bool bool_value
	VariantV1IntValue      = 3  // optional int64 int_value
	VariantV1FloatValue    = 4  // optional double float_value
	VariantV1StringValue   = 5  // optional string string_value
	VariantV1BlobValue     = 6  // optional bytes blob_value
	VariantV1MessageValue  = 7  // optional bytes message_value
	VariantV1FourccValue   = 8  // optional string fourcc_value
	VariantV1UintValue     = 9  // optional uint64 uint_value
	VariantV1EntityIDValue = 10 // optional EntityId entity_id_value
)

// FieldKey
const (
	FieldKeyProgram  = 1 // required uint32 program
	FieldKeyGroup    = 2 // required uint32 group
	FieldKeyField    = 3 // required uint32 field
	FieldKeyUniqueID = 4 // optional uint64 unique_id
)

// Variant (v2)
const (
	VariantBoolValue   = 1 // optional bool bool_value
	VariantIntValue    = 2 // optional int64 int_value
	VariantFloatValue  = 3 // optional double float_value
	VariantStringValue = 4 // optional string string_value
	VariantBlobValue   = 5 // optional bytes blob_value
	VariantUintValue   = 6 // optional uint64 uint_value
)

// Attribute
const (
	AttributeName  = 1 // optional string name
	AttributeValue = 2 // optional Variant value
)

// ProcessTaskRequest
const (
	ProcessTaskRequestAttribute = 1 // repeated Attribute attribute
	ProcessTaskRequestPayload   = 2 // repeated Attribute payload
)

// ProcessTaskResponse
const (
	ProcessTaskResponseResult = 1 // repeated Attribute result
)
