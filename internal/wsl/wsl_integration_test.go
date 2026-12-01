//go:build integration

package wsl

import (
	"context"
	"testing"
	"time"
)

func TestListIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ds, err := List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		t.Logf("%-16s v%d default=%v running=%v state=%s size=%d ondisk=%d sparse=%v uid=%d base=%s vhd=%s flags=%s pkg=%s",
			d.Name, d.Version, d.Default, d.Running, d.StateString(), d.FileSize, d.OnDisk, d.Sparse, d.DefaultUID, d.BasePath, d.VhdPath, d.FlagNames(), d.PackageName)
		if d.Running {
			u, tot, err := InsideUsage(ctx, d.Name)
			t.Logf("   inside: used=%d total=%d err=%v", u, tot, err)
		}
	}
	t.Logf("default root: %s", DefaultRoot(ds))
	on, err := ListOnline(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("online: %d entries, first=%+v", len(on), on[0])
}
