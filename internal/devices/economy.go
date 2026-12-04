package devices

import (
	"context"
	"fmt"
	"sync"

	"github.com/holtdroid/holtdroid/contract"
)

// EconomyMemory is the Android container's memory limit in economy mode:
// above the 1.2 GiB a device with ten apps open needs, below the provider's
// default.
const EconomyMemory = "1536Mi"

const (
	constrainedMemoryPerSlot = 5 << 29
	constrainedCores         = 2
)

// Constrained says whether a host is too small for devices at full size:
// under 2.5 GiB of memory per slot or at most two CPU cores. reason is
// empty when it isn't.
func Constrained(host contract.HostInfo, slots int) (bool, string) {
	slots = max(slots, 1)
	switch {
	case host.MemoryTotal > 0 && host.MemoryTotal/int64(slots) < constrainedMemoryPerSlot:
		return true, fmt.Sprintf("%.1f GiB of memory for %d devices", float64(host.MemoryTotal)/(1<<30), slots)
	case host.Cores > 0 && host.Cores <= constrainedCores:
		return true, fmt.Sprintf("%d CPU cores", host.Cores)
	}
	return false, ""
}

// Host is the machine the provider runs its devices on and its number of
// slots, from the provider's inventory.
func (c *Client) Host(ctx context.Context) (contract.HostInfo, int, error) {
	inv, err := c.p.Inventory(ctx)
	if err != nil {
		return contract.HostInfo{}, 0, providerError(err)
	}
	for _, d := range inv.Devices {
		if d.Host != nil {
			return *d.Host, len(inv.Devices), nil
		}
	}
	if inv.Host != nil {
		return *inv.Host, len(inv.Devices), nil
	}
	return contract.HostInfo{}, len(inv.Devices), nil
}

func (c *Client) constrained(ctx context.Context) (bool, string) {
	host, slots, err := c.Host(ctx)
	if err != nil {
		c.opts.Logger.Warn("reading the provider's host", "err", err)
		return false, ""
	}
	return Constrained(host, slots)
}

func economyOn(spec contract.DeviceSpec) bool {
	return spec.Resources != nil && spec.Resources.Memory == EconomyMemory
}

func withEconomy(spec contract.DeviceSpec, on, zram bool) contract.DeviceSpec {
	switch {
	case on:
		r := contract.DeviceResources{Memory: EconomyMemory}
		if zram {
			r.Swap = EconomyMemory
		}
		if spec.Resources != nil {
			r.CPU = spec.Resources.CPU
		}
		spec.Resources = &r
	case economyOn(spec):
		r := *spec.Resources
		r.Memory = ""
		if r.Swap == EconomyMemory {
			r.Swap = ""
		}
		spec.Resources = &r
		if r == (contract.DeviceResources{}) {
			spec.Resources = nil
		}
	}
	return spec
}

func (c *Client) zram(ctx context.Context) bool {
	host, _, err := c.Host(ctx)
	return err == nil && host.Zram > 0
}

// SetEconomy turns economy mode on or off: the memory limit applies from the
// next start, the animations at once while the device runs.
func (c *Client) SetEconomy(ctx context.Context, id string, on bool) (Device, error) {
	if b := c.busyNow(id); b != "" {
		return Device{}, busyError(b)
	}
	d, err := c.get(ctx, id)
	if err != nil {
		return Device{}, err
	}
	if economyOn(d.DeviceSpec) != on {
		if d, err = c.p.PutDevice(ctx, id, withEconomy(d.DeviceSpec, on, c.zram(ctx))); err != nil {
			return Device{}, providerError(err)
		}
	}
	if d.State == contract.DeviceRunning && d.Run != nil {
		c.applyAnimations(ctx, d, true)
	}
	return c.viewNow(ctx, d)
}

// SweepEconomy turns animations off on running economy devices once per run,
// and gives economy devices made before the host had zram their swap.
func (c *Client) SweepEconomy(ctx context.Context) error {
	list, err := c.p.ListDevices(ctx)
	if err != nil {
		return providerError(err)
	}
	zram := sync.OnceValue(func() bool { return c.zram(ctx) })
	for _, d := range list {
		if d.Owner != Owner || !economyOn(d.DeviceSpec) {
			continue
		}
		if swapMissing(d.DeviceSpec) && c.busyNow(d.ID) == "" && zram() {
			if _, err := c.p.PutDevice(ctx, d.ID, withEconomy(d.DeviceSpec, true, true)); err != nil {
				c.opts.Logger.Warn("giving the economy device its swap", "device", d.ID, "err", err)
			}
		}
		if d.State == contract.DeviceRunning && d.Run != nil && d.Run.State == contract.StateReady {
			c.applyAnimations(ctx, d, false)
		}
	}
	return nil
}

func swapMissing(spec contract.DeviceSpec) bool {
	return economyOn(spec) && spec.Resources.Swap == ""
}

func (c *Client) applyAnimations(ctx context.Context, d contract.Device, force bool) {
	c.mu.Lock()
	done := c.animated[d.ID].Equal(d.Run.CreatedAt)
	c.mu.Unlock()
	if done && !force {
		return
	}
	scale := 1.0
	if economyOn(d.DeviceSpec) {
		scale = 0
	}
	url, err := c.AgentURL(ctx, d.ID)
	if err == nil {
		_, err = c.opts.UpdateDevice(ctx, url, contract.DeviceSettings{AnimationScale: &scale})
	}
	if err != nil {
		c.opts.Logger.Warn("setting the device's animations", "device", d.ID, "err", err)
		return
	}
	c.mu.Lock()
	c.animated[d.ID] = d.Run.CreatedAt
	c.mu.Unlock()
}

const prepareTries = 3

// SweepPrepare runs Options.Prepare on running devices whose agent is ready,
// once per run; a failure is retried on the next passes, up to three tries.
func (c *Client) SweepPrepare(ctx context.Context) error {
	if c.opts.Prepare == nil {
		return nil
	}
	list, err := c.p.ListDevices(ctx)
	if err != nil {
		return providerError(err)
	}
	for _, d := range list {
		if d.Owner != Owner || d.State != contract.DeviceRunning || d.Run == nil || d.Run.State != contract.StateReady {
			continue
		}
		c.mu.Lock()
		p := c.prepared[d.ID]
		if !p.run.Equal(d.Run.CreatedAt) {
			p = prepared{run: d.Run.CreatedAt}
		}
		skip := p.done || p.tries >= prepareTries
		if !skip {
			p.tries++
		}
		c.prepared[d.ID] = p
		c.mu.Unlock()
		if skip {
			continue
		}
		url, err := c.AgentURL(ctx, d.ID)
		if err == nil {
			err = c.opts.Prepare(ctx, d.ID, url)
		}
		if err != nil {
			c.opts.Logger.Warn("preparing the device", "device", d.ID, "try", p.tries, "err", err)
			continue
		}
		c.mu.Lock()
		p.done = true
		c.prepared[d.ID] = p
		c.mu.Unlock()
	}
	return nil
}
