package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"github.com/sivchari/go-quint"
)

type fixture struct {
	Sources map[string]string `json:"sources"`
	Traces  [][]fixtureStep   `json:"traces"`
}

type fixtureStep struct {
	Action string                     `json:"action"`
	Args   []json.RawMessage          `json:"args"`
	Want   map[string]json.RawMessage `json:"want"`
}

type parameter struct {
	Name string
	Type string
}

type actionBinding struct {
	Name   string
	Method string
	Params []parameter
}

type fieldBinding struct {
	Name  string
	Field string
}

type replayPlan struct {
	Package  string
	Receiver string
	Fixture  string
	Actions  []actionBinding
	Fields   []fieldBinding
}

func sourceHash(source []byte) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256(source))
}

func outputPaths(entry string) (test, data string) {
	stem := strings.TrimSuffix(entry, ".qnt")
	return stem + "_quintetto_test.go", path.Join("testdata", stem+".quintetto.json")
}

func check(dir, entry string, source []byte) error {
	test, data := outputPaths(entry)
	stale := func(reason string) error {
		return fmt.Errorf("%s; run quintetto generate %q", reason, filepath.Join(dir, entry))
	}
	raw, err := os.ReadFile(filepath.Join(dir, data))
	if errors.Is(err, os.ErrNotExist) {
		return stale("missing " + data)
	}
	if err != nil {
		return err
	}
	var recorded struct {
		Sources map[string]string `json:"sources"`
	}
	if err := json.Unmarshal(raw, &recorded); err != nil {
		return stale(fmt.Sprintf("invalid %s: %v", data, err))
	}
	if len(recorded.Sources) != 1 || recorded.Sources[entry] != sourceHash(source) {
		return stale(entry + " changed since " + data + " was generated")
	}
	if err := requireGenerated(filepath.Join(dir, test), false); err != nil {
		return stale(err.Error())
	}
	return nil
}

func requireGenerated(filename string, allowMissing bool) error {
	existing, err := os.Open(filename)
	if err != nil {
		if allowMissing && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer existing.Close()
	prefix := make([]byte, len(banner))
	if _, err := io.ReadFull(existing, prefix); err != nil || string(prefix) != banner {
		return fmt.Errorf("%s is not a quintetto-generated test", filename)
	}
	return nil
}

func planReplay(pkg, receiver, filename string, module quint.Module, methods map[string][]parameter) (replayPlan, error) {
	plan := replayPlan{Package: pkg, Receiver: receiver, Fixture: filename}
	fields := make(map[string]string)
	actions := make(map[string]string)
	for _, def := range module.Declarations {
		switch {
		case def.Kind == "var":
			field, err := exported(def.Name)
			if err != nil {
				return plan, err
			}
			if other, ok := fields[field]; ok {
				return plan, fmt.Errorf("variables %q and %q both match Go field %s", other, def.Name, field)
			}
			fields[field] = def.Name
			plan.Fields = append(plan.Fields, fieldBinding{Name: def.Name, Field: field})
		case def.Kind == "def" && def.Qualifier == "action":
			method, err := exported(def.Name)
			if err != nil {
				return plan, err
			}
			if other, ok := actions[method]; ok {
				return plan, fmt.Errorf("actions %q and %q both match Go method %s", other, def.Name, method)
			}
			actions[method] = def.Name
			if params, ok := methods[method]; ok {
				plan.Actions = append(plan.Actions, actionBinding{Name: def.Name, Method: method, Params: params})
			}
		}
	}
	slices.SortFunc(plan.Fields, func(a, b fieldBinding) int { return strings.Compare(a.Name, b.Name) })
	slices.SortFunc(plan.Actions, func(a, b actionBinding) int { return strings.Compare(a.Name, b.Name) })
	return plan, nil
}

func makeFixture(entry string, source []byte, plan replayPlan, traces []quint.Trace) (fixture, error) {
	recorded := fixture{Sources: map[string]string{entry: sourceHash(source)}}
	actions := make(map[string]actionBinding, len(plan.Actions))
	for _, action := range plan.Actions {
		actions[action.Name] = action
	}
	var transitions int
	for index, trace := range traces {
		steps := make([]fixtureStep, 0, len(trace.States))
		for _, state := range trace.States {
			step, err := recordStep(plan, actions, state)
			if err != nil {
				return fixture{}, fmt.Errorf("trace %d step %d: %w", index, state.Index, err)
			}
			steps = append(steps, step)
		}
		transitions += max(0, len(steps)-1)
		recorded.Traces = append(recorded.Traces, steps)
	}
	if transitions == 0 {
		return fixture{}, errors.New("Quint produced no transitions to test")
	}
	return recorded, nil
}

func recordStep(plan replayPlan, actions map[string]actionBinding, state quint.State) (fixtureStep, error) {
	action, ok := actions[state.Action]
	if !ok {
		method, err := exported(state.Action)
		if err != nil {
			return fixtureStep{}, err
		}
		return fixtureStep{}, fmt.Errorf("action %q needs Go method %s.%s", state.Action, plan.Receiver, method)
	}
	if len(action.Params) != len(state.Picks) {
		return fixtureStep{}, fmt.Errorf("action %q recorded %d inputs for %d parameters", state.Action, len(state.Picks), len(action.Params))
	}
	step := fixtureStep{
		Action: state.Action,
		Args:   make([]json.RawMessage, 0, len(action.Params)),
		Want:   make(map[string]json.RawMessage, len(plan.Fields)),
	}
	for _, param := range action.Params {
		value, ok := state.Picks[param.Name]
		if !ok {
			return fixtureStep{}, fmt.Errorf("action %q needs a recorded input named %q", state.Action, param.Name)
		}
		arg, err := fixtureValue(value)
		if err != nil {
			return fixtureStep{}, err
		}
		step.Args = append(step.Args, arg)
	}
	for _, field := range plan.Fields {
		want, err := fixtureValue(state.Variables[field.Name])
		if err != nil {
			return fixtureStep{}, fmt.Errorf("state variable %q: %w", field.Name, err)
		}
		step.Want[field.Name] = want
	}
	if len(step.Want) != len(state.Variables) {
		return fixtureStep{}, errors.New("recorded state includes variables without Go field bindings")
	}
	return step, nil
}

func fixtureValue(value quint.Value) (json.RawMessage, error) {
	if n, err := quint.BigInt(value); err == nil {
		return json.RawMessage(n.String()), nil
	}
	var decoded any
	if err := json.Unmarshal(value, &decoded); err != nil {
		return nil, err
	}
	switch decoded.(type) {
	case string, bool:
		return value, nil
	default:
		return nil, fmt.Errorf("unsupported Quint value %s", value)
	}
}

//go:embed replay.gotmpl
var replaySource string

var replayTemplate = template.Must(template.New("replay").Funcs(template.FuncMap{"quote": strconv.Quote}).Parse(replaySource))

func emitReplay(plan replayPlan) ([]byte, error) {
	var out bytes.Buffer
	if err := replayTemplate.Execute(&out, plan); err != nil {
		return nil, err
	}
	return format.Source(out.Bytes())
}

func saveReplay(test, data string, runner, cases []byte) error {
	if err := os.MkdirAll(filepath.Dir(data), 0o755); err != nil {
		return err
	}
	if err := writeArtifact(test, runner); err != nil {
		return err
	}
	return writeArtifact(data, cases)
}

func writeArtifact(filename string, data []byte) error {
	previous, err := os.ReadFile(filename)
	if err == nil && bytes.Equal(previous, data) {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(filename), ".quintetto-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(data)
	if err := errors.Join(writeErr, temp.Chmod(0o644), temp.Close()); err != nil {
		return err
	}
	return os.Rename(temp.Name(), filename)
}
