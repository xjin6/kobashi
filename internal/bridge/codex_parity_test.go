package bridge

import (
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"
)

func TestCodexV243BehaviorParity(t *testing.T) {
	data, err := os.ReadFile("testdata/codex-v243.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Operation string
		Args      []any
		Expected  any
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 80 {
		t.Fatal("missing current Fast parity coverage")
	}
	for i, c := range cases {
		t.Run(fmt.Sprintf("%03d/%s", i, c.Operation), func(t *testing.T) {
			var result any
			switch c.Operation {
			case "select":
				result = selectModels(objectList(c.Args[0], "data"))
			case "catalog":
				result = buildCatalog(objectList(c.Args[0], "models"), objectList(c.Args[1], "data"))
			case "tier":
				body, alias, failure := resolveServiceTier(obj(c.Args[0]), objectList(c.Args[1], "data"))
				value := object{"body": body}
				if alias.From != "" {
					value["modelAlias"] = object{"from": alias.From, "to": alias.To}
				}
				if failure != nil {
					value["error"] = failure
				}
				result = value
			case "repair":
				body, rules, _ := repairRequest(obj(c.Args[0]), obj(c.Args[1]))
				result = object{"body": body, "constraints": rules}
			default:
				t.Fatal("unknown operation", c.Operation)
			}
			var normalized any
			if err := json.Unmarshal(jsonBytes(result), &normalized); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(normalized, c.Expected) {
				t.Fatalf("Go behavior differs from v2.4.3 JS\nactual: %s\nexpected: %s", jsonBytes(normalized), jsonBytes(c.Expected))
			}
		})
	}
}
