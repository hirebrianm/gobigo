package checkreport_test

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/hirebrianm/gobigo/internal/checkreport"
)

// FuzzDecode checks failure atomicity and round trips through the CLI encoder.
func FuzzDecode(f *testing.F) {
	document := marshal(f, richReport(f))
	for _, seed := range []string{
		document, document + "\n", rawSeparators(document),
		strings.ReplaceAll(document, "o", `\u006f`),
		remarshalFixture(f, unmarshalFixture(f, document)),
		withoutMember(f, document, "counts"),
		`{"schema":"gobigo.check/v1","mode":42}`,
		`{"schema":"gobigo.check/v1"}`, "", "not json", "{", "null", "[]",
	} {
		f.Add([]byte(seed))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64<<10 {
			return
		}
		input := bytes.Clone(data)
		decoded, err := checkreport.Decode(data)
		if !bytes.Equal(input, data) {
			t.Fatal("Decode modified its input")
		}
		if err != nil {
			if !reflect.DeepEqual(decoded, checkreport.Report{}) {
				t.Error("Decode returned a partial report on failure")
			}
			return
		}
		again, err := checkreport.Decode([]byte(marshal(t, decoded)))
		if err != nil {
			t.Fatalf("Decode refused the CLI encoding of its own report: %v", err)
		}
		if !reflect.DeepEqual(again, decoded) {
			t.Error("CLI round trip changed the report")
		}
	})
}
