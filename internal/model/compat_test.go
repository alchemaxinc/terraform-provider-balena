package model

import "testing"

func compatModel() *Model {
	return &Model{
		Entities: []Entity{
			{
				Name: "application", TerraformName: "application",
				Fields: []Field{
					{APIName: "id", TerraformName: "id", DeclaredType: "Integer", Kind: KIND_INTEGER},
					{APIName: "app_name", TerraformName: "app_name", DeclaredType: "Short Text", Kind: KIND_STRING, Writable: true, Nullable: true},
					{APIName: "created_at", TerraformName: "created_at", DeclaredType: "Date Time", Kind: KIND_DATETIME, Writable: true},
					{APIName: "is_of__class", TerraformName: "is_of__class", DeclaredType: "Short Text", Kind: KIND_STRING, Writable: true, Enum: []string{"fleet", "app"}},
					{APIName: "organization", TerraformName: "organization", DeclaredType: "Integer", Kind: KIND_INTEGER, Reference: "organization"},
				},
			},
			{
				Name: "release", TerraformName: "release",
				Fields: []Field{{APIName: "id", TerraformName: "id", DeclaredType: "Integer", Kind: KIND_INTEGER}},
			},
			{
				Name: "device", TerraformName: "device",
				Fields: []Field{{APIName: "id", TerraformName: "id", DeclaredType: "Integer", Kind: KIND_INTEGER}},
			},
			{
				Name: "organization", TerraformName: "organization",
				Fields: []Field{{APIName: "id", TerraformName: "id", DeclaredType: "Integer", Kind: KIND_INTEGER}},
			},
			{
				Name: "service", TerraformName: "service",
				Fields: []Field{{APIName: "id", TerraformName: "id", DeclaredType: "Integer", Kind: KIND_INTEGER}},
			},
		},
	}
}

func appField(m *Model, apiName string) *Field {
	for i := range m.Entities[0].Fields {
		if m.Entities[0].Fields[i].APIName == apiName {
			return &m.Entities[0].Fields[i]
		}
	}
	panic("no field " + apiName)
}

func TestCompare(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(m *Model)
		want   Class
		desc   string
	}{
		{"no change", func(m *Model) {}, CLASS_NONE, ""},
		{"synonyms only", func(m *Model) { m.Entities[0].Synonyms = []string{"fleet"} }, CLASS_NONE, ""},
		{"source only", func(m *Model) { m.Source.Version = "99"; m.Version = 2 }, CLASS_NONE, ""},
		{"entity removed", func(m *Model) { m.Entities = m.Entities[:4] }, CLASS_BREAKING, "entity removed"},
		{"entity added", func(m *Model) {
			m.Entities = append(m.Entities, Entity{Name: "extra", TerraformName: "extra"})
		}, CLASS_ADDITIVE, "entity added"},
		{"entity renamed", func(m *Model) { m.Entities[1].Name = "release2" }, CLASS_BREAKING, "entity removed"},
		{"entity terraform name changed", func(m *Model) { m.Entities[1].TerraformName = "rel" }, CLASS_BREAKING, "terraform name changed from release to rel"},
		{"field added", func(m *Model) {
			m.Entities[0].Fields = append(m.Entities[0].Fields, Field{APIName: "x", TerraformName: "x", Kind: KIND_STRING})
		}, CLASS_ADDITIVE, "field added"},
		{"field removed", func(m *Model) { m.Entities[0].Fields = m.Entities[0].Fields[:4] }, CLASS_BREAKING, "field removed"},
		{"short text to text", func(m *Model) { appField(m, "app_name").DeclaredType = "Text" }, CLASS_ADDITIVE, "declared type changed from Short Text to Text"},
		{"date time to text", func(m *Model) {
			f := appField(m, "created_at")
			f.DeclaredType, f.Kind = "Text", KIND_STRING
		}, CLASS_BREAKING, "kind changed from datetime to string"},
		{"reference target changed", func(m *Model) { appField(m, "organization").Reference = "device" }, CLASS_BREAKING, `reference changed from "organization" to "device"`},
		{"reference added", func(m *Model) { appField(m, "app_name").Reference = "device" }, CLASS_BREAKING, `reference changed from "" to "device"`},
		{"reference removed", func(m *Model) { appField(m, "organization").Reference = "" }, CLASS_BREAKING, `reference changed from "organization" to ""`},
		{"writable to read-only", func(m *Model) { appField(m, "app_name").Writable = false }, CLASS_BREAKING, "writable changed from true to false"},
		{"read-only to writable", func(m *Model) { appField(m, "id").Writable = true }, CLASS_ADDITIVE, "writable changed from false to true"},
		{"nullable to not nullable", func(m *Model) { appField(m, "app_name").Nullable = false }, CLASS_BREAKING, "nullable changed from true to false"},
		{"not nullable to nullable", func(m *Model) { appField(m, "created_at").Nullable = true }, CLASS_ADDITIVE, "nullable changed from false to true"},
		{"enum value removed", func(m *Model) { appField(m, "is_of__class").Enum = []string{"fleet"} }, CLASS_BREAKING, "enum value app removed"},
		{"enum value added", func(m *Model) { appField(m, "is_of__class").Enum = []string{"fleet", "app", "x"} }, CLASS_ADDITIVE, "enum value x added"},
		{"enum gained", func(m *Model) { appField(m, "app_name").Enum = []string{"a"} }, CLASS_BREAKING, "enum added, values restricted"},
		{"enum lost", func(m *Model) { appField(m, "is_of__class").Enum = nil }, CLASS_ADDITIVE, "enum removed"},
		{"enum reordered", func(m *Model) { appField(m, "is_of__class").Enum = []string{"app", "fleet"} }, CLASS_NONE, ""},
		{"field terraform name changed", func(m *Model) { appField(m, "app_name").TerraformName = "name" }, CLASS_BREAKING, "terraform name changed from app_name to name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			next := compatModel()
			tt.mutate(next)
			changes, class := Compare(compatModel(), next)
			if class != tt.want {
				t.Fatalf("class = %v, want %v (changes: %+v)", class, tt.want, changes)
			}
			if tt.desc == "" {
				if len(changes) != 0 {
					t.Fatalf("changes = %+v, want none", changes)
				}
				return
			}
			for _, c := range changes {
				if c.Description == tt.desc {
					return
				}
			}
			t.Fatalf("no change with description %q in %+v", tt.desc, changes)
		})
	}
}

func TestCompareOrderAndFields(t *testing.T) {
	next := compatModel()
	next.Entities[0].Fields = append(next.Entities[0].Fields, Field{APIName: "z", TerraformName: "z", Kind: KIND_STRING})
	appField(next, "app_name").Writable = false
	next.Entities = append(next.Entities[:1], next.Entities[2:]...)
	next.Entities = append(next.Entities, Entity{Name: "extra", TerraformName: "extra"})

	changes, class := Compare(compatModel(), next)
	if class != CLASS_BREAKING {
		t.Fatalf("class = %v", class)
	}
	want := []Change{
		{Entity: "application", Field: "app_name", Description: "writable changed from true to false", Breaking: true},
		{Entity: "application", Field: "z", Description: "field added"},
		{Entity: "release", Description: "entity removed", Breaking: true},
		{Entity: "extra", Description: "entity added"},
	}
	if len(changes) != len(want) {
		t.Fatalf("changes = %+v", changes)
	}
	for i := range want {
		if changes[i] != want[i] {
			t.Errorf("changes[%d] = %+v, want %+v", i, changes[i], want[i])
		}
	}
}

func TestClassString(t *testing.T) {
	for c, want := range map[Class]string{CLASS_NONE: "none", CLASS_ADDITIVE: "additive", CLASS_BREAKING: "breaking"} {
		if got := c.String(); got != want {
			t.Errorf("Class(%d).String() = %q, want %q", c, got, want)
		}
	}
}

func TestEntityCountGuard(t *testing.T) {
	tests := []struct {
		name    string
		oldN    int
		nextN   int
		wantErr bool
	}{
		{"same", 10, 10, false},
		{"exactly 20% down", 10, 8, false},
		{"exactly 20% up", 10, 12, false},
		{"30% down", 10, 7, true},
		{"more than 20% up", 10, 13, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckEntityCount(&Model{Entities: make([]Entity, tt.oldN)}, &Model{Entities: make([]Entity, tt.nextN)})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %t", err, tt.wantErr)
			}
			if err != nil && err.Error() != "entity count changed by more than 20%" {
				t.Fatalf("err text = %q", err)
			}
		})
	}
}

func TestBumpVersions(t *testing.T) {
	withKindChange := func(m *Model) {
		f := appField(m, "created_at")
		f.DeclaredType, f.Kind = "Text", KIND_STRING
	}

	t.Run("kind change bumps resource", func(t *testing.T) {
		next := compatModel()
		withKindChange(next)
		got := BumpVersions(compatModel(), next, nil)
		if len(got) != 1 || got["application"] != 2 {
			t.Fatalf("got %v", got)
		}
	})

	t.Run("existing version incremented once and input kept", func(t *testing.T) {
		next := compatModel()
		withKindChange(next)
		appField(next, "id").Kind = KIND_STRING
		in := map[string]int64{"application": 3, "gone": 5}
		got := BumpVersions(compatModel(), next, in)
		if got["application"] != 4 || got["gone"] != 5 || len(got) != 2 {
			t.Fatalf("got %v", got)
		}
		if in["application"] != 3 || len(in) != 2 {
			t.Fatalf("input mutated: %v", in)
		}
	})

	t.Run("no kind change", func(t *testing.T) {
		next := compatModel()
		appField(next, "app_name").DeclaredType = "Text"
		got := BumpVersions(compatModel(), next, nil)
		if len(got) != 0 {
			t.Fatalf("got %v", got)
		}
	})

	t.Run("non resource is not bumped", func(t *testing.T) {
		next := compatModel()
		next.Entities[1].Fields[0].Kind = KIND_STRING
		got := BumpVersions(compatModel(), next, nil)
		if len(got) != 0 {
			t.Fatalf("got %v", got)
		}
	})
}

func TestBumpVersionsKeysByTerraformName(t *testing.T) {
	old := compatModel()
	next := compatModel()
	next.Entities[0].TerraformName = "fleet"
	appField(next, "created_at").Kind = KIND_STRING
	got := BumpVersions(old, next, map[string]int64{})
	if got["fleet"] != 2 || len(got) != 1 {
		t.Fatalf("got %v", got)
	}
}
