// Package model contains the data structures used throughout the LocalGo application
package model

const DefaultPort = 53317

// DeviceType defines the type of the device.
type DeviceType string

const (
	DeviceTypeMobile   DeviceType = "mobile"
	DeviceTypeDesktop  DeviceType = "desktop"
	DeviceTypeWeb      DeviceType = "web"
	DeviceTypeHeadless DeviceType = "headless"
	DeviceTypeServer   DeviceType = "server"
)

// ProtocolType defines the protocol type.
type ProtocolType string

const (
	ProtocolTypeHTTP  ProtocolType = "http"
	ProtocolTypeHTTPS ProtocolType = "https"
)

// DeviceInfo contains information about the current device
type DeviceInfo struct {
	Alias        string
	Version      string
	DeviceModel  *string
	DeviceType   DeviceType
	Fingerprint  string
	Port         int
	DownloadDir  string
	IP           string
	Download     bool
	HttpsEnabled bool
}

// ToInfoDto converts DeviceInfo to InfoDto
func (d *DeviceInfo) ToInfoDto() InfoDto {
	return InfoDto{
		Alias:       d.Alias,
		Version:     d.Version,
		DeviceModel: d.DeviceModel,
		DeviceType:  d.DeviceType,
		Fingerprint: d.Fingerprint,
		Download:    d.Download,
	}
}

// ToRegisterDto converts DeviceInfo to RegisterDto
func (d *DeviceInfo) ToRegisterDto() RegisterDto {
	protocol := ProtocolTypeHTTP
	if d.HttpsEnabled {
		protocol = ProtocolTypeHTTPS
	}

	return RegisterDto{
		Alias:       d.Alias,
		Version:     d.Version,
		DeviceModel: d.DeviceModel,
		DeviceType:  d.DeviceType,
		Fingerprint: d.Fingerprint,
		Port:        d.Port,
		Protocol:    protocol,
		Download:    d.Download,
	}
}

// ToMulticastDto converts DeviceInfo to MulticastDto
func (d *DeviceInfo) ToMulticastDto(announce bool) MulticastDto {
	protocol := ProtocolTypeHTTP
	if d.HttpsEnabled {
		protocol = ProtocolTypeHTTPS
	}

	return MulticastDto{
		Alias:       d.Alias,
		Version:     d.Version,
		DeviceModel: d.DeviceModel,
		DeviceType:  d.DeviceType,
		Fingerprint: d.Fingerprint,
		Port:        d.Port,
		Protocol:    protocol,
		Download:    d.Download,
		Announce:    announce,
	}
}

// InfoDto represents the response for /info and /register endpoints.
// Also used as the info block in prepare-upload requests (port + protocol required).
//
// The Token and HasWebInterface fields are the protocol v3 equivalents of
// Fingerprint and Download. They are omitempty so v2 wire output is unchanged
// when only the v2 fields are populated.
type InfoDto struct {
	Alias           string       `json:"alias"`
	Version         string       `json:"version"`
	DeviceModel     *string      `json:"deviceModel"` // nullable
	DeviceType      DeviceType   `json:"deviceType"`
	Fingerprint     string       `json:"fingerprint"`
	Token           string       `json:"token,omitempty"`
	Port            int          `json:"port,omitempty"`
	Protocol        ProtocolType `json:"protocol,omitempty"`
	Download        bool         `json:"download"`
	HasWebInterface bool         `json:"hasWebInterface,omitempty"`
}

// EffectiveFingerprint returns the v2 fingerprint, falling back to the v3
// token when a v3 peer populated only that field.
func (d InfoDto) EffectiveFingerprint() string {
	if d.Fingerprint != "" {
		return d.Fingerprint
	}
	return d.Token
}

// RegisterDto represents the request body for /register endpoint (sent by the discoverer).
type RegisterDto struct {
	Alias       string       `json:"alias"`
	Version     string       `json:"version"`
	DeviceModel *string      `json:"deviceModel"` // nullable
	DeviceType  DeviceType   `json:"deviceType"`
	Fingerprint string       `json:"fingerprint"`
	Port        int          `json:"port"`
	Protocol    ProtocolType `json:"protocol"` // "http" or "https"
	Download    bool         `json:"download"`
}

// MulticastDto represents the UDP discovery message.
type MulticastDto struct {
	Alias       string       `json:"alias"`
	Version     string       `json:"version"`
	DeviceModel *string      `json:"deviceModel"` // nullable
	DeviceType  DeviceType   `json:"deviceType"`
	Fingerprint string       `json:"fingerprint"`
	Port        int          `json:"port"`
	Protocol    ProtocolType `json:"protocol"` // http | https
	Download    bool         `json:"download"`
	Announce    bool         `json:"announce"` // True if initial announcement, false if response
}

// PrepareUploadRequestDto is sent to prepare file uploads
type PrepareUploadRequestDto struct {
	Info  InfoDto            `json:"info"`
	Files map[string]FileDto `json:"files"`
}

// FileDto contains information about a file being uploaded
type FileDto struct {
	ID       string        `json:"id"`
	FileName string        `json:"fileName"`
	Size     int64         `json:"size"`
	FileType string        `json:"fileType"`
	SHA256   *string       `json:"sha256,omitempty"`   // Use pointer for nullable
	Preview  *string       `json:"preview,omitempty"`  // Use pointer for nullable
	Metadata *FileMetadata `json:"metadata,omitempty"` // Use pointer for nullable
}

// FileMetadata holds optional file metadata (added in v2.2)
type FileMetadata struct {
	Modified *string `json:"modified,omitempty"` // Using string for ISO 8601 format
	Accessed *string `json:"accessed,omitempty"` // Using string for ISO 8601 format
}

// PrepareUploadResponseDto is returned after a successful upload preparation
type PrepareUploadResponseDto struct {
	SessionID string            `json:"sessionId"`
	Files     map[string]string `json:"files"`
}

// ReceiveRequestResponseDto is returned for download preparations
type ReceiveRequestResponseDto struct {
	Info      InfoDto            `json:"info"` // Added Info field as per protocol spec
	SessionID string             `json:"sessionId"`
	Files     map[string]FileDto `json:"files"` // Changed to use FileDto
}

// StatusDto contains status information for a file
type StatusDto struct {
	Status string `json:"status"`
}
