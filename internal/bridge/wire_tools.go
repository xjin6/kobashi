package bridge

// Each adapter locates only its protocol's named function fields, then maps
// declarations, forced choices and replayed calls together to avoid collisions.
func normalizeToolFields(fields []object) (antigravityToolNames, error) {
	names := make([]string, 0, len(fields))
	for _, field := range fields {
		names = append(names, str(field["name"]))
	}
	mapping, err := antigravityNameMap(names)
	if err != nil {
		return mapping, err
	}
	for _, field := range fields {
		original := str(field["name"])
		if wire := mapping.wire(original); wire != original {
			field["name"] = wire
		}
	}
	return mapping, nil
}

func (n antigravityToolNames) aliases() map[string]string {
	var out map[string]string
	for wire, original := range n.wireToOriginal {
		if wire != original {
			if out == nil {
				out = map[string]string{}
			}
			out[wire] = original
		}
	}
	return out
}
