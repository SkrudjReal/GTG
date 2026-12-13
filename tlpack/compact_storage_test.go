package tlpack

import (
	"bytes"
	"runtime"
	"testing"
)

func TestSparseObjectAliasesAndReencode(t *testing.T) {
	r := compileText(t, "item#1 flags:# a:flags.0?int b:flags.1?long c:flags.2?true d:flags.3?int e:flags.4?int f:flags.5?int id:long name:string = Item;\n")
	original, err := r.Build("item", map[string]Value{"id": VInt64(42), "name": VString("owned")})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := Encode(original)
	if err != nil {
		t.Fatal(err)
	}
	o, _, err := DecodeWith(r, wire, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	dense, _, err := DecodeWithArena(r, wire, Limits{}, new(Arena))
	if err != nil {
		t.Fatal(err)
	}
	alias := *o
	copyObj := o.Copy()
	if o.Len() != 9 || o.Len() != o.Plan().Len() {
		t.Fatal("incorrect logical length")
	}
	for i := 0; i < o.Len(); i++ {
		v, ok := o.ValueAt(i)
		w, _ := dense.ValueAt(i)
		if !ok || v.Kind() != w.Kind() {
			t.Fatalf("slot %d", i)
		}
	}
	for _, v := range []*Object{o, &alias, copyObj} {
		got, err := Encode(v)
		if err != nil || !bytes.Equal(got, wire) {
			t.Fatalf("round trip: %x %v", got, err)
		}
		if ObjectToDynamic(v).Fields["id"] != int64(42) {
			t.Fatal("lost late required field")
		}
		count := 0
		v.EachField(func(string, Value) bool { count++; return true })
		if count != 3 {
			t.Fatal(count)
		}
	}
	if !alias.Set("a", VInt32(12)) {
		t.Fatal("set through alias")
	}
	v, _ := o.Field("a")
	if n, ok := v.Int32(); !ok || n != 12 {
		t.Fatal("alias failed")
	}
	encoded, err := Encode(o)
	if err != nil || len(encoded) != len(wire)+4 {
		t.Fatal("incorrect expanded flags")
	}
	if err := DecodeIntoWith(r, &alias, wire, Limits{}, nil); err != nil {
		t.Fatal(err)
	}
	if v, _ := o.Field("a"); v.Kind() != KindInvalid {
		t.Fatal("stale optional value")
	}
	clear(wire)
	if v, _ := copyObj.Field("name"); v.Borrowed() {
		t.Fatal("copy still borrowed")
	} else if s, _ := v.String(); s != "owned" {
		t.Fatal("lost copied string")
	}
}

func TestValueBackingAndUnknownCopy(t *testing.T) {
	raw := []byte{1, 2, 3, 4}
	original := VUnknown(Unknown{ID: 0xfedcba98, Raw: raw})
	cp := original.Copy()
	text := VString(string(bytes.Repeat([]byte("y"), 80)))
	list := VList([]Value{cp, text})
	clear(raw)
	runtime.GC()
	values, _ := list.List()
	u, ok := values[0].Unknown()
	if !ok || u.ID != 0xfedcba98 || !bytes.Equal(u.Raw, []byte{1, 2, 3, 4}) {
		t.Fatal("unknown copy lost its ID or bytes")
	}
	if s, ok := values[1].String(); !ok || s != string(bytes.Repeat([]byte("y"), 80)) {
		t.Fatal("string storage")
	}
}

func TestLargeFieldAndFollowingData(t *testing.T) {
	r := compileText(t, "item#1 data:bytes = Item;\nmore#2 data:bytes id:long = More;\n")
	for _, name := range []string{"item", "more"} {
		for _, n := range []int{254, 255, 256, 257, 512 << 10} {
			src := bytes.Repeat([]byte{0xaa}, n)
			p, _ := r.PlanByName(name)
			o := NewObject(p)
			o.Set("data", BorrowBytes(src))
			if name == "more" {
				o.Set("id", VInt64(123))
			}
			want, err := EncodeTo(make([]byte, 0, n+32), o)
			if err != nil {
				t.Fatal(err)
			}
			got, err := Encode(o)
			clear(src)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("%s %d: %v", name, n, err)
			}
		}
	}
}
