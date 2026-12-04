package devices

import (
	"testing"

	"github.com/holtdroid/holtdroid/contract"
)

func TestWithEconomy(t *testing.T) {
	economy := &contract.DeviceResources{Memory: EconomyMemory}
	economySwap := &contract.DeviceResources{Memory: EconomyMemory, Swap: EconomyMemory}
	for _, tt := range []struct {
		name     string
		in       *contract.DeviceResources
		on, zram bool
		want     *contract.DeviceResources
	}{
		{"on", nil, true, false, economy},
		{"on with zram", nil, true, true, economySwap},
		{"on keeps cpu", &contract.DeviceResources{CPU: "2"}, true, true, &contract.DeviceResources{Memory: EconomyMemory, CPU: "2", Swap: EconomyMemory}},
		{"off", economy, false, false, nil},
		{"off drops economy swap", economySwap, false, true, nil},
		{"off keeps cpu", &contract.DeviceResources{Memory: EconomyMemory, CPU: "2", Swap: EconomyMemory}, false, false, &contract.DeviceResources{CPU: "2"}},
		{"off leaves other devices", &contract.DeviceResources{Memory: "4Gi", Swap: "1Gi"}, false, true, &contract.DeviceResources{Memory: "4Gi", Swap: "1Gi"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := withEconomy(contract.DeviceSpec{Resources: tt.in}, tt.on, tt.zram).Resources
			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Fatalf("resources = %+v, want %+v", got, tt.want)
			}
		})
	}
}
