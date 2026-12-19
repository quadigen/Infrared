package libs

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestCollectEnumConstantsAcceptsStringAndNumericClangValues(t *testing.T) {
	root := clangASTNode{
		Kind: "TranslationUnitDecl",
		Inner: []clangASTNode{
			{
				Kind: "EnumDecl",
				Name: "NuklearFlags",
				Inner: []clangASTNode{
					{Kind: "EnumConstantDecl", Name: "NK_ZERO", Value: json.RawMessage(`0`)},
					{Kind: "EnumConstantDecl", Name: "NK_ONE", Value: json.RawMessage(`"1"`)},
					{Kind: "EnumConstantDecl", Name: "NK_TWO"},
				},
			},
		},
	}

	values := make(map[string]int64)
	if err := collectEnumConstants(&root, values); err != nil {
		t.Fatal(err)
	}
	expected := map[string]int64{
		"NK_ZERO": 0,
		"NK_ONE":  1,
		"NK_TWO":  2,
	}
	if !reflect.DeepEqual(values, expected) {
		t.Fatalf("enum values = %#v, want %#v", values, expected)
	}
}
