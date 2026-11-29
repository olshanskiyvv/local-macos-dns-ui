// Package launcher builds the launchd plist for running the daemon.
package launcher

import "fmt"

// Label is the launchd service label / bundle identifier.
const Label = "ru.olshanskiyvv.localdns"

// Legacy labels from the first release, removed during install.
const (
	LegacyLabel      = "com.olshanskiyvv.localdns"
	LegacyProxyLabel = "com.olshanskiyvv.localdns.proxy"
)

// ProxyLabel is the root daemon that binds port 80.
const ProxyLabel = "ru.olshanskiyvv.localdns.proxy"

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

func tlsArg(tls bool) string {
	if tls {
		return "\n    <string>--tls</string>"
	}
	return ""
}

// ProxyPlist renders a root LaunchDaemon running `localdns proxy` on port 80.
func ProxyPlist(binPath, configPath string, tls bool) []byte {
	return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>%s</string>
  <key>ProgramArguments</key>
  <array>
    <string>%s</string>
    <string>proxy</string>
    <string>--port</string>
    <string>80</string>%s
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>EnvironmentVariables</key>
  <dict>
    <key>LOCALDNS_CONFIG</key>
    <string>%s</string>
  </dict>
  <key>StandardErrorPath</key>
  <string>/tmp/localdns-proxy.err</string>
</dict>
</plist>
`, ProxyLabel, binPath, configPath, tlsArg(tls)))
}
