// Public adaptation: configurable room routing and deployment-neutral packaging.
// SPDX-License-Identifier: Apache-2.0
package devicevoice

import (
	"fmt"
	"os/exec"
	"strings"
)

func SupportedHardware(model string) bool {
	return model == "LX04" || model == "X08E"
}

func localHardware(model, device, sdk string) (string, error) {
	for _, target := range []struct{ model, sdk string }{{"LX04", "27"}, {"X08E", "28"}} {
		if sdk == target.sdk && (strings.EqualFold(model, target.model) || strings.EqualFold(device, "mi_"+target.model) || strings.EqualFold(device, target.model)) {
			return target.model, nil
		}
	}
	return "", fmt.Errorf("unsupported local model %q, device %q, SDK %q", model, device, sdk)
}

func LocalHardware() (string, error) {
	prop := func(name string) string {
		out, _ := exec.Command("/system/bin/getprop", name).Output()
		return strings.TrimSpace(string(out))
	}
	return localHardware(prop("ro.product.model"), prop("ro.product.device"), prop("ro.build.version.sdk"))
}
