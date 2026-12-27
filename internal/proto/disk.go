package proto

import (
	"regexp"
	"strconv"
	"strings"
)

// Disk encryption. Recovery keys travel only in TDisk frames, never as the arguments or the result of a command: those
// end up in the job list and the activity log.
//
//	server -> agent  Name DiskAsk:    report the state and the recovery keys the PC can read
//	agent  -> server Name DiskReport: Data is a DiskReport; ID is set when the agent waits for DiskStored
//	server -> agent  Name DiskStored: the keys of report ID are safely on disk; Err when they are not
//	server -> agent  Name DiskCheck:  is Msg the recovery key of this Mac? Answered with DiskChecked and the same ID
//	agent  -> server Name DiskChecked: Msg is "true", "false" or "unknown"
const (
	DiskAsk     = "ask"
	DiskReportT = "report"
	DiskStored  = "stored"
	DiskCheck   = "check"
	DiskChecked = "checked"
)

// States of the system drive.
const (
	DiskOff        = "off"
	DiskOn         = "on"
	DiskEncrypting = "encrypting"
	DiskDecrypting = "decrypting"
	DiskPaused     = "paused"  // encrypted, but the protection is suspended or not switched on yet
	DiskRestart    = "restart" // Windows: starts after the next restart, when the hardware test has passed
	DiskWaiting    = "waiting" // Mac: starts when the person signs out or in and types their password
	DiskUnknown    = "unknown" // cannot be read on this PC
)

// Kinds of encryption.
const (
	DiskBitLocker = "bitlocker"
	DiskFileVault = "filevault"
	DiskLUKS      = "luks"
)

// FileVaultID stands in for the key ID on a Mac, where a key has none.
const FileVaultID = "filevault"

// DiskKey is one recovery key and the ID that the locked PC shows for it.
type DiskKey struct {
	ID  string `json:"id"`
	Key string `json:"key"`
}

// DiskReport is the state of the system drive.
type DiskReport struct {
	Kind    string    `json:"kind"`
	State   string    `json:"state"`
	Volume  string    `json:"volume,omitempty"`
	Percent int       `json:"percent,omitempty"`
	CanTurn bool      `json:"canTurn,omitempty"` // Helm can turn encryption on here
	Why     string    `json:"why,omitempty"`     // why not, or what went wrong the last time
	Failed  bool      `json:"failed,omitempty"`  // the hardware test before encryption did not pass
	Keys    []DiskKey `json:"keys,omitempty"`
	All     bool      `json:"all,omitempty"` // Keys is every key that opens the drive now, so any other one is out of date
}

var (
	reBitLockerKey = regexp.MustCompile(`^[0-9]{6}(-[0-9]{6}){7}$`)
	reBitLockerID  = regexp.MustCompile(`^[0-9A-F]{8}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{4}-[0-9A-F]{12}$`)
	reFileVaultKey = regexp.MustCompile(`^[A-Z0-9]{4}(-[A-Z0-9]{4}){5}$`)
)

// CleanDiskKey brings a key and its ID into the form they are stored in. ok is false when it cannot be a recovery key.
func CleanDiskKey(kind string, k DiskKey) (DiskKey, bool) {
	k.Key = strings.ToUpper(strings.TrimSpace(k.Key))
	k.ID = strings.ToUpper(strings.Trim(strings.TrimSpace(k.ID), "{}"))
	switch kind {
	case DiskFileVault:
		k.ID = FileVaultID
		return k, reFileVaultKey.MatchString(k.Key)
	case DiskBitLocker:
		if !reBitLockerID.MatchString(k.ID) || !reBitLockerKey.MatchString(k.Key) {
			return k, false
		}
		for _, g := range strings.Split(k.Key, "-") { // every group is a multiple of 11 below 65536*11
			if n, _ := strconv.Atoi(g); n%11 != 0 || n >= 720896 {
				return k, false
			}
		}
		return k, true
	}
	return k, false
}
