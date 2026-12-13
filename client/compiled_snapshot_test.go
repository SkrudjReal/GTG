package client

import (
	"github.com/i-execute/GTG/schema"
	"testing"
)

func TestTransferLanesShareCompiledRegistry(t *testing.T) {
	_, base, cfg := startFakeClient(t, nil)
	if err := base.SetSchema(schema.Builtin(), schema.BuiltinLayer()+1); err != nil {
		t.Fatal(err)
	}
	snap := base.ActiveSnapshot()
	opts, err := (TransferOptions{ConnectionsPerDC: 2}).normalized(true)
	if err != nil {
		t.Fatal(err)
	}
	pool, _, err := dialManagedLanes(t.Context(), snap, cfg, 0, nil, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.close()
	for _, lane := range pool.lanes {
		if err := lane.Connect(t.Context()); err != nil {
			t.Fatal(err)
		}
		native := lane.session.(*Client)
		if lane.ActiveRegistry() != snap.Registry || native.ActiveRegistry() != snap.Registry || native.ActiveLayer() != snap.Layer {
			t.Fatal("lane recompiled or replaced snapshot")
		}
		if err := lane.SetSchema(snap.Schema, snap.Layer+1); err != nil {
			t.Fatal(err)
		}
		if native.ActiveRegistry() != lane.ActiveRegistry() || native.ActiveRegistry() == snap.Registry || base.ActiveLayer() != snap.Layer {
			t.Fatal("session update did not remain local to the lane")
		}
	}
}
