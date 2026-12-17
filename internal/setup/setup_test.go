package setup

import "testing"

func TestScope(t *testing.T) {
	for _, input := range []Scope{{}, {"1", "test", "Bad Space"}, {"a", "test", "ns"}, {"123", "t/e", "ns"}} {
		if input.Validate() == nil {
			t.Fatal("应拒绝无效查询范围")
		}
	}
	if err := (Scope{"123", "test", "team-dev"}).Validate(); err != nil {
		t.Fatal(err)
	}
}
