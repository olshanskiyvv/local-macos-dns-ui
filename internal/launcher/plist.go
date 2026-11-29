// Package launcher builds the launchd plist for running the daemon.
package launcher

import "fmt"

// Label is the launchd service label / bundle identifier.
const Label = "com.olshanskiyvv.localdns"

// Plist renders a user LaunchAgent that keeps `localdns serve` running.
func Plist(binPath string, webPort int) []byte {
	return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>%s</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>serve</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>EnvironmentVariables</key>
  <dict>
    <key>LOCALDNS_WEB_PORT</key>
    <string>%d</string>
  </dict>
</dict>
</plist>
`, Label, binPath, webPort))
}
