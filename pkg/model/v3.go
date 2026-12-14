package model

// Protocol v3 DTOs. Field shapes mirror the upstream implementation
// (localsend/localsend packages/core/src/http/dto.rs): the v2 "fingerprint"
// becomes "token" and "download" becomes "hasWebInterface". Transfer DTOs
// (prepare-upload/upload/cancel) are unchanged from v2, so the v2 handlers
// serve the v3 routes as aliases.

// NonceRequestDto is the request body for POST /api/localsend/v3/nonce.
// The nonce is base64url-encoded without padding (URL_SAFE_NO_PAD upstream).
type NonceRequestDto struct {
	Nonce string `json:"nonce"`
}

// NonceResponseDto is the response body for POST /api/localsend/v3/nonce.
type NonceResponseDto struct {
	Nonce string `json:"nonce"`
}

// RegisterRequestDtoV3 is the request body for POST /api/localsend/v3/register.
// Enum values arrive uppercase ("DESKTOP", "HTTPS") per upstream serde.
type RegisterRequestDtoV3 struct {
	Alias           string       `json:"alias"`
	Version         string       `json:"version"`
	DeviceModel     *string      `json:"deviceModel,omitempty"`
	DeviceType      DeviceType   `json:"deviceType,omitempty"`
	Token           string       `json:"token"`
	Port            int          `json:"port"`
	Protocol        ProtocolType `json:"protocol"`
	HasWebInterface bool         `json:"hasWebInterface,omitempty"`
}

// RegisterResponseDtoV3 is the response body for POST /api/localsend/v3/register.
// DeviceType is emitted uppercase to match the upstream v3 wire format.
type RegisterResponseDtoV3 struct {
	Alias           string     `json:"alias"`
	Version         string     `json:"version"`
	DeviceModel     *string    `json:"deviceModel,omitempty"`
	DeviceType      DeviceType `json:"deviceType,omitempty"`
	Token           string     `json:"token"`
	HasWebInterface bool       `json:"hasWebInterface,omitempty"`
}
