package deploykit

import "time"

type Upkeep struct {
	RebootNeeded   bool     `json:"rebootNeeded"`
	RebootPackages []string `json:"rebootPackages"`

	Updates   *PendingUpdates `json:"updates"`
	SSHLogins []*SSHLogin     `json:"sshLogins"`
	Ports     []*OpenPort     `json:"ports"`
}

type PendingUpdates struct {
	CheckedAt         time.Time         `json:"checkedAt,omitzero"`
	SecurityAutomatic bool              `json:"securityAutomatic"`
	Packages          []*PackageUpgrade `json:"packages"`
}

type PackageUpgrade struct {
	Name      string `json:"name"`
	Installed string `json:"installed,omitempty"`
	Available string `json:"available"`
	Security  bool   `json:"security"`
}

type SSHLogin struct {
	User     string    `json:"user"`
	Password bool      `json:"password"`
	Keys     []*SSHKey `json:"keys"`
}

type SSHKey struct {
	Type        string `json:"type"`
	Fingerprint string `json:"fingerprint"`
	Comment     string `json:"comment,omitempty"`
	OneCommand  bool   `json:"oneCommand"`
	Deploykit   bool   `json:"deploykit"`
}

type OpenPort struct {
	Port    int    `json:"port"`
	Address string `json:"address,omitempty"`
	Process string `json:"process,omitempty"`
}
