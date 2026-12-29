package updates

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// windowsName is Windows' name and build, e.g. "Windows 11 (build 26100)". Windows 11 still calls itself 10.0.
func windowsName() string {
	v := windows.RtlGetVersion()
	name := "Windows 10"
	switch {
	case v.ProductType != 1: // not a workstation
		name = "Windows Server"
	case v.BuildNumber >= 22000:
		name = "Windows 11"
	}
	return fmt.Sprintf("%s (build %d)", name, v.BuildNumber)
}
