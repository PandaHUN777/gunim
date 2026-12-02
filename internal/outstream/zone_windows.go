package outstream

import "os"

// zoneInternet is the Zone.Identifier a browser writes beside a download
// from the internet.
const zoneInternet = "[ZoneTransfer]\r\nZoneId=3\r\n"

// markUntrusted marks the file at p as downloaded from the internet, in
// its Zone.Identifier stream, which NTFS keeps beside it.
func markUntrusted(p string) error {
	return os.WriteFile(p+":Zone.Identifier", []byte(zoneInternet), 0o644)
}
