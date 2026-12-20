package classless

import (
	"encoding/json"
	"os"
	"testing"
)

// Simulates every example of the page, quickly.
func TestExamples(t *testing.T) {
	text, err := os.ReadFile("../../web/examples.json")
	if err != nil {
		t.Fatal(err)
	}
	examples := map[string]json.RawMessage{}
	if err := json.Unmarshal(text, &examples); err != nil {
		t.Fatal(err)
	}
	for name, example := range examples {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			request := &Request{}
			if err := json.Unmarshal(example, request); err != nil {
				t.Fatal(err)
			}
			request.Search, request.Iterations = "quick", 20
			report := &Report{}
			if err := json.Unmarshal((&Simulator{}).RunJSON(mustMarshal(t, request)), report); err != nil {
				t.Fatal(err)
			}
			if report.Error != "" {
				t.Fatal(report.Error)
			}
			score := report.DPS.Average
			switch report.Goal {
			case "hps":
				score = report.HPS.Average
			case "tps":
				score = report.Threat.Average
			}
			if score < 200 || score > 4000 {
				t.Errorf("%s %.0f is not believable", report.Goal, score)
			}
			if len(report.Warnings) > 0 {
				t.Errorf("warnings: %v", report.Warnings)
			}
			again, err := ReadBuild(&Request{Build: report.Link})
			if err != nil || again.Link != report.Link || again.TE != report.Build.TE || again.AE != report.Build.AE {
				t.Errorf("the link does not give the same build back: %v", err)
			}
		})
	}
}

func mustMarshal(t *testing.T, value any) []byte {
	text, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return text
}
