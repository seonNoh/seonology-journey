package convert

import "testing"

func TestStart(t *testing.T) {
	for range 2 {
		if err := Start(); err != nil {
			t.Fatal(err)
		}
	}
}
