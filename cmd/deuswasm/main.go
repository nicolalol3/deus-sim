//go:build js && wasm

// Command deuswasm is the simulator for the browser and for Node.
// It sets the global object deusSim, described in web/engine.js.
package main

import (
	"encoding/json"
	"fmt"
	"syscall/js"

	"github.com/wowsims/wotlk/sim/classless"
)

// The plan of the last request whose jobs this worker had to score.
var scoring struct {
	text      string
	plan      *classless.Plan
	simulator *classless.Simulator
}

func main() {
	classless.RegisterClassless()
	js.Global().Set("deusSim", js.ValueOf(map[string]any{
		"run":     js.FuncOf(run),
		"score":   js.FuncOf(score),
		"options": js.FuncOf(func(js.Value, []js.Value) any { return encode(classless.GetOptions()) }),
		"build":   js.FuncOf(build),
	}))
	if ready := js.Global().Get("deusSimReady"); ready.Type() == js.TypeFunction {
		ready.Invoke()
	}
	select {}
}

func encode(value any) string {
	text, err := json.Marshal(value)
	if err != nil {
		text, _ = json.Marshal(map[string]string{"error": err.Error()})
	}
	return string(text)
}

// run(request, progress, evaluate) returns a promise of the report. With
// evaluate(request, jobs), which returns a promise of the scores, the search
// for the rotation is shared with other workers.
func run(_ js.Value, args []js.Value) any {
	text := args[0].String()
	progress, evaluate := js.Undefined(), js.Undefined()
	if len(args) > 1 {
		progress = args[1]
	}
	if len(args) > 2 {
		evaluate = args[2]
	}
	return promise(func() any {
		simulator := &classless.Simulator{}
		if progress.Type() == js.TypeFunction {
			simulator.Progress = func(message string, done float64) { progress.Invoke(message, done) }
		}
		if evaluate.Type() == js.TypeFunction {
			simulator.Evaluate = func(_ *classless.Plan, jobs []classless.Job) []float64 {
				result, ok := await(evaluate.Invoke(text, encode(jobs)))
				if !ok {
					panic("a worker stopped: " + result.Call("toString").String())
				}
				scores := make([]float64, len(jobs))
				for i := range scores {
					scores[i] = result.Index(i).Float()
				}
				return scores
			}
		}
		return string(simulator.RunJSON([]byte(text)))
	})
}

// score(request, jobs) returns the score of each job.
func score(_ js.Value, args []js.Value) (result any) {
	defer func() {
		if problem := recover(); problem != nil {
			result = js.Global().Get("Error").New(fmt.Sprint(problem))
		}
	}()
	if text := args[0].String(); scoring.plan == nil || scoring.text != text {
		request := &classless.Request{}
		if err := json.Unmarshal([]byte(text), request); err != nil {
			panic(err)
		}
		plan, err := classless.NewPlan(request)
		if err != nil {
			panic(err)
		}
		scoring.text, scoring.plan, scoring.simulator = text, plan, &classless.Simulator{}
	}
	var jobs []classless.Job
	if err := json.Unmarshal([]byte(args[1].String()), &jobs); err != nil {
		panic(err)
	}
	scores := make([]any, len(jobs))
	for i := range jobs {
		scores[i] = scoring.simulator.Score(scoring.plan, &jobs[i])
	}
	return js.ValueOf(scores)
}

// build(request) reads a build without simulating it.
func build(_ js.Value, args []js.Value) any {
	request := &classless.Request{}
	if err := json.Unmarshal([]byte(args[0].String()), request); err != nil {
		return encode(map[string]string{"error": err.Error()})
	}
	result, err := classless.ReadBuild(request)
	if err != nil {
		return encode(map[string]string{"error": err.Error()})
	}
	return encode(result)
}

func promise(work func() any) js.Value {
	var executor js.Func
	executor = js.FuncOf(func(_ js.Value, args []js.Value) any {
		go func() {
			defer executor.Release()
			args[0].Invoke(work())
		}()
		return nil
	})
	return js.Global().Get("Promise").New(executor)
}

func await(value js.Value) (js.Value, bool) {
	type outcome struct {
		value js.Value
		ok    bool
	}
	done := make(chan outcome, 1)
	resolved := js.FuncOf(func(_ js.Value, args []js.Value) any { done <- outcome{args[0], true}; return nil })
	rejected := js.FuncOf(func(_ js.Value, args []js.Value) any { done <- outcome{args[0], false}; return nil })
	defer resolved.Release()
	defer rejected.Release()
	value.Call("then", resolved, rejected)
	result := <-done
	return result.value, result.ok
}
