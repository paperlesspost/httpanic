package httpanic

import (
	"encoding/json"
	"fmt"
)

// Marshal marshals the given value to JSON.
// panics if there is an error.
func Marshal(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(fmt.Sprintf("could not marshal: %#v err: %v", v, err))
	}
	return b
}

// Unmarshal unmarshals the given JSON to the given value.
// panics if there is an error.
func Unmarshal(data []byte, v any) {
	err := json.Unmarshal(data, v)
	if err != nil {
		panic(fmt.Sprintf("could not unmarshal data: %s err: %v", data, err))
	}
}
