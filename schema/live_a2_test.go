//go:build integration

package schema

import (
	"context"
	"os"
	"testing"

	"github.com/i-execute/GTG/schema"
)

func TestLiveDesktopValidate(t *testing.T) {
	if os.Getenv("GTG_LIVE") != "1" {
		t.Skip("live schema check is not enabled")
	}
	store, err := NewDesktop(DesktopOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := store.Fetch(context.Background())
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	report, value, err := Validate(context.Background(), bundle, ValidateOptions{
		BuiltinLayer:    schema.BuiltinLayer(),
		BuiltinDecls:    len(schema.BuiltinSchema().Declarations()),
		MinCRCRatio:     0.70,
		MinDeclarations: 1000,
	})
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	t.Logf("layer=%d builtin=%d tdlib=%d decls=%d ctors=%d methods=%d crc=%.3f (%d/%d) commit=%s source=%s warns=%v",
		report.Layer, report.BuiltinLayer, report.TDLibLayer, report.Declarations, report.Constructors, report.Methods,
		report.CRCRatio, report.CRCMatches, report.CRCMismatch, report.Commit[:12], report.Source, report.Warnings)
	if value == nil {
		t.Fatal("nil schema")
	}
	if report.Layer < schema.BuiltinLayer() {
		t.Fatal("layer below builtin")
	}
}
