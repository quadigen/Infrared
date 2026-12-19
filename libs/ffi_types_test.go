package libs

import (
	"testing"

	"github.com/go-webgpu/goffi/types"
)

func TestResolveLibraryCTypeHandlesRecursiveStructPointers(t *testing.T) {
	record := &clangStruct{
		Name:      "Node",
		Tag:       "struct",
		Size:      16,
		Alignment: 8,
		Fields: []clangField{
			{Name: "next", Type: "struct Node *", Offset: 0},
			{Name: "value", Type: "int", Offset: 8},
		},
	}
	structs := map[string]*clangStruct{"struct Node": record}

	resolved, err := resolveLibraryCType("struct Node", nil, structs, false)
	if err != nil {
		t.Fatalf("resolve recursive Node struct: %v", err)
	}
	if resolved.kind != cStruct || resolved.descriptor.Size != 16 || resolved.descriptor.Alignment != 8 {
		t.Fatalf("unexpected struct descriptor: %#v", resolved)
	}

	pointer, err := resolveLibraryCType("struct Node *", nil, structs, false)
	if err != nil {
		t.Fatalf("resolve recursive Node pointer: %v", err)
	}
	if pointer.kind != cPointer || pointer.descriptor != types.PointerTypeDescriptor {
		t.Fatalf("recursive struct pointer should remain opaque: %#v", pointer)
	}

	aliased, err := resolveLibraryCType("NodePtr", map[string]string{"NodePtr": "struct Node *"}, structs, false)
	if err != nil {
		t.Fatalf("resolve aliased recursive Node pointer: %v", err)
	}
	if aliased.kind != cPointer {
		t.Fatalf("aliased recursive struct pointer should remain opaque: %#v", aliased)
	}
}
