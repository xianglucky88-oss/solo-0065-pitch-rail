package workbench

import "fmt"

func noteName(midi int) string {
	names := [12]string{"C", "C♯", "D", "D♯", "E", "F", "F♯", "G", "G♯", "A", "A♯", "B"}
	return fmt.Sprintf("%s%d", names[midi%12], midi/12-1)
}
