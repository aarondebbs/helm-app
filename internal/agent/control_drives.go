package agent

import (
	"regexp"
	"strings"

	"helm/internal/proto"
)

var reUSBInstance = regexp.MustCompile(`(?i)^USB\\VID_([0-9A-F]{4})&PID_([0-9A-F]{4})\\(.+)$`)

// parseUSBInstance reads the identity from a Windows device name such as USB\VID_0781&PID_5581\4C530001. The parts of a
// combined device (…&MI_00…) are passed over. Windows makes up a name with & in it when there is no serial number.
func parseUSBInstance(s string) (id string, noSerial bool) {
	m := reUSBInstance.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	serial := m[3]
	if strings.Contains(serial, "&") {
		serial = ""
	}
	return proto.DriveID(m[1], m[2], serial), serial == ""
}

// instanceOfInterface turns \\?\usbstor#disk&ven_x#serial#{guid} into the device name USBSTOR\DISK&VEN_X\SERIAL.
func instanceOfInterface(path string) string {
	path = strings.TrimPrefix(path, `\\?\`)
	if i := strings.LastIndex(path, "#{"); i >= 0 {
		path = path[:i]
	}
	return strings.ToUpper(strings.ReplaceAll(path, "#", `\`))
}

// driveName puts maker and model together the way they are printed on the drive.
func driveName(vendor, model string) string {
	vendor, model = strings.Join(strings.Fields(vendor), " "), strings.Join(strings.Fields(model), " ")
	low := strings.ToLower(vendor)
	switch {
	case low == "" || low == "generic" || low == "usb" || strings.HasPrefix(strings.ToLower(model), low):
	case model == "":
		model = vendor
	default:
		model = vendor + " " + model
	}
	if model == "" {
		return "USB drive"
	}
	if r := []rune(model); len(r) > 60 {
		model = string(r[:60])
	}
	return model
}
