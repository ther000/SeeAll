//go:build windows

package system

import "testing"

func TestFixedVolumesLiveSMART(t *testing.T) {
	vols := fixedVolumes()
	if len(vols) == 0 {
		t.Skip("no fixed volumes on this host")
	}
	for _, v := range vols {
		t.Logf("%s (%s): temp=%v(%.0fC) health=%v(%d%%) written=%.2fGB poh=%dh crit=0x%x",
			v.Drive, v.Label, v.HasTemp, v.TempC, v.HasHealth, v.HealthPct,
			v.WrittenBytes/(1<<30), v.PowerOnHours, v.CriticalWarning)
		if v.HasHealth && (v.HealthPct < 0 || v.HealthPct > 100) {
			t.Errorf("%s invalid health %d", v.Drive, v.HealthPct)
		}
	}
}
