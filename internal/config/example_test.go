package config

import (
	"os"
	"testing"
)

func TestExampleConfigParses(t *testing.T) {
	b, err := os.ReadFile("../../examples/trysquare.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(b)
	if err != nil {
		t.Fatalf("examples/trysquare.yaml: %v", err)
	}
	if !c.FailOn.Survivors {
		t.Error("the example does not set fail_on.survivors: true")
	}
}
