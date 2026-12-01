package resources

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestBuildEvents(t *testing.T) {
	t.Run("unset sends nothing", func(t *testing.T) {
		for _, v := range []types.String{types.StringNull(), types.StringUnknown(), types.StringValue("")} {
			got, err := buildEvents(v)
			if err != nil || got != nil {
				t.Errorf("expected nil, nil for %v; got %s, %v", v, got, err)
			}
		}
	})

	t.Run("an object goes as written", func(t *testing.T) {
		in := `{"visit":{"atMostEvery":"8h","setColumns":{"new_portallastvisit":"{now}"}}}`
		got, err := buildEvents(types.StringValue(in))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if string(got) != in {
			t.Errorf("expected %s, got %s", in, got)
		}
	})

	t.Run("anything else is refused", func(t *testing.T) {
		for _, in := range []string{`[1]`, `"x"`, `{"visit":`} {
			if _, err := buildEvents(types.StringValue(in)); err == nil {
				t.Errorf("expected an error for %s", in)
			}
		}
	})
}
