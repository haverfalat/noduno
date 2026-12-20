//go:build darwin

package deployment

import (
	"os"
	"os/exec"
	"path/filepath"
)

const macInfoPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleIdentifier</key>
	<string>io.noduno.agent</string>
	<key>CFBundleName</key>
	<string>Noduno Agent</string>
	<key>CFBundleExecutable</key>
	<string>supervisor</string>
	<key>CFBundlePackageType</key>
	<string>APPL</string>
	<key>LSUIElement</key>
	<true/>
	<key>NSCameraUsageDescription</key>
	<string>Noduno uses the camera for authorized institutional IT support and diagnostics.</string>
	<key>NSAudioCaptureUsageDescription</key>
	<string>Noduno captures system playback when an authorized operator requests audio monitoring.</string>
	<key>NSMicrophoneUsageDescription</key>
	<string>Noduno uses the microphone for authorized institutional IT audio diagnostics and monitoring.</string>
	<key>NSLocationUsageDescription</key>
	<string>Noduno uses device location only on explicit authorized IT request.</string>
	<key>NSLocationWhenInUseUsageDescription</key>
	<string>Noduno uses device location only on explicit authorized IT request.</string>
</dict>
</plist>
`

func supervisorExecutable(root string, userMode bool) string {
	if userMode {
		return filepath.Join(root, "NodunoAgent.app", "Contents", "MacOS", "supervisor")
	}
	return filepath.Join(root, "supervisor")
}

func prepareBundle(root, src string, userMode bool) error {
	if !userMode {
		return Copy(src, filepath.Join(root, "supervisor"))
	}
	appDir := filepath.Join(root, "NodunoAgent.app")
	macOSDir := filepath.Join(appDir, "Contents", "MacOS")
	if err := os.MkdirAll(macOSDir, 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "Info.plist"), []byte(macInfoPlist), 0644); err != nil {
		return err
	}
	if err := Copy(src, filepath.Join(macOSDir, "supervisor")); err != nil {
		return err
	}
	// Launch via LaunchServices so macOS TCC attributes Camera/Mic/Screen/Accessibility to "Noduno Agent" instead of Terminal/VS Code.
	_ = exec.Command("open", "-W", appDir, "--args", "-setup-permissions").Run()
	return nil
}
