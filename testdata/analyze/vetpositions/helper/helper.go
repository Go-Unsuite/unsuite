package helper

import "os"

func Environment() {
	_ = os.Setenv("IMPORTED_HELPER", "value")
}
