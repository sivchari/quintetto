package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"go/format"
	"io"
	"maps"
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
	Sources    map[string]string `json:"sources"`
	Simulation quint.Options     `json:"simulation"`
	Traces     [][]fixtureStep   `json:"traces"`
}

type fixtureStep struct {
	Action string                     `json:"action"`
	Args   []json.RawMessage          `json:"args"`
	Want   map[string]json.RawMessage `json:"want"`
	Result *fixtureResult             `json:"result,omitempty"`
}

// quintettoResult is a specification-only state variable used to record
// expected return values. It is never matched to a field on the Go receiver.
const resultVariable = "quintettoResult"

type fixtureResult struct {
	Value  json.RawMessage `json:"value,omitzero"`
	Failed bool            `json:"failed"`
}

func marshalFixture(recorded fixture) ([]byte, error) {
	// Keep the committed fixture stable when regenerating with the same inputs.
	data, err := jsonv2.Marshal(recorded, jsonv2.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

type methodSignature struct {
	Params  []parameter
	Returns []string
}

type parameter struct {
	Name   string
	Type   string
	Scalar bool
}

type actionBinding struct {
	Name         string
	Method       string
	Params       []parameter
	ReturnsValue bool
	ReturnsError bool
	ScalarResult string
}

type replayPlan struct {
	Package   string
	Receiver  string
	Fixture   string
	Temporary bool
	Compound  bool
	UsesSet   bool
	Sets      bool
	Maps      bool
	Actions   []actionBinding
	Fields    []fieldBinding
}

func sourceHash(source []byte) string {
	return fmt.Sprintf("sha256:%x", sha256.Sum256(source))
}

func outputPaths(entry string) (test, data string) {
	stem := strings.TrimSuffix(entry, ".qnt")
	return stem + "_quintetto_test.go", path.Join("testdata", stem+".quintetto.json")
}

func check(dir, entry string) error {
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
	if _, ok := recorded.Sources[entry]; !ok {
		return stale("missing source hash for " + entry)
	}
	for _, name := range slices.Sorted(maps.Keys(recorded.Sources)) {
		if name == "" || filepath.IsAbs(name) || filepath.ToSlash(filepath.Clean(name)) != name || !strings.HasSuffix(name, ".qnt") {
			return stale("invalid source path " + name)
		}
		source, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return stale(fmt.Sprintf("cannot read source %s: %v", name, err))
		}
		if recorded.Sources[name] != sourceHash(source) {
			return stale(name + " changed since " + data + " was generated")
		}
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

func planReplay(pkg, receiver, filename string, modules []quint.Module, bindings receiverBindings, traces []quint.Trace) (replayPlan, error) {
	plan := replayPlan{Package: pkg, Receiver: receiver, Fixture: filename}
	if len(traces) == 0 || len(traces[0].States) == 0 {
		return plan, errors.New("Quint produced no initial state to replay")
	}
	state := traces[0].States[0].Variables
	_, hasResult := state[resultVariable]
	fields := make(map[string]string)
	for _, name := range slices.Sorted(maps.Keys(state)) {
		if name == resultVariable {
			continue
		}
		field, err := exported(name)
		if err != nil {
			return plan, err
		}
		if other, ok := fields[field]; ok {
			return plan, fmt.Errorf("variables %q and %q both match Go field %s", other, name, field)
		}
		fields[field] = name
		binding := bindings.bindField(fieldBinding{Name: name, Field: field, Receiver: receiver, Path: field, Label: name}, bindings.fields[field], state[name])
		plan.Compound = plan.Compound || binding.needsDecoder()
		plan.UsesSet = plan.UsesSet || binding.usesSet()
		plan.Fields = append(plan.Fields, binding)
	}

	actions := make(map[string]string)
	for _, module := range modules {
		for _, decl := range module.Declarations {
			if decl.Kind != "def" || decl.Qualifier != "action" {
				continue
			}
			method, err := exported(decl.Name)
			if err != nil {
				continue // Only replayed actions and exported Go methods form bindings.
			}
			sig, ok := bindings.methods[method]
			if !ok {
				continue
			}
			if other, exists := actions[method]; exists {
				if other != decl.Name {
					return plan, fmt.Errorf("actions %q and %q both match Go method %s", other, decl.Name, method)
				}
				continue
			}
			actions[method] = decl.Name
			binding, err := bindAction(decl.Name, method, sig, hasResult)
			if err != nil {
				return plan, err
			}
			for index := range binding.Params {
				param := &binding.Params[index]
				param.Scalar = bindings.scalar(param.Type)
				plan.Compound = plan.Compound || !param.Scalar
			}
			if binding.ReturnsValue {
				if bindings.scalar(sig.Returns[0]) {
					binding.ScalarResult = sig.Returns[0]
				} else {
					plan.Compound = true
				}
			}
			plan.Actions = append(plan.Actions, binding)
		}
	}
	slices.SortFunc(plan.Actions, func(a, b actionBinding) int { return strings.Compare(a.Name, b.Name) })
	return plan, nil
}

func bindAction(name, method string, sig methodSignature, hasResult bool) (actionBinding, error) {
	binding := actionBinding{Name: name, Method: method, Params: sig.Params}
	if hasResult {
		switch {
		case len(sig.Returns) == 0:
		case len(sig.Returns) == 1:
			binding.ReturnsError = sig.Returns[0] == "error"
			binding.ReturnsValue = !binding.ReturnsError
		case len(sig.Returns) == 2 && sig.Returns[0] != "error" && sig.Returns[1] == "error":
			binding.ReturnsValue, binding.ReturnsError = true, true
		default:
			return binding, fmt.Errorf("action %q: supported Go returns are T, error, or (T, error)", name)
		}
	}
	return binding, nil
}

func makeFixture(files map[string]string, options quint.Options, plan replayPlan, traces []quint.Trace) (fixture, error) {
	recorded := fixture{Sources: make(map[string]string, len(files)), Simulation: options}
	for name, source := range files {
		recorded.Sources[name] = sourceHash([]byte(source))
	}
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
		want, err := field.fixture(state.Variables[field.Name])
		if err != nil {
			return fixtureStep{}, fmt.Errorf("state variable %q: %w", field.Name, err)
		}
		step.Want[field.Name] = want
	}
	result, hasResult := state.Variables[resultVariable]
	if action.ReturnsValue || action.ReturnsError || (hasResult && state.Action != "init") {
		var raw struct {
			Value  quint.Value
			Failed *bool
		}
		if err := json.Unmarshal(result, &raw); err != nil || raw.Failed == nil {
			return fixtureStep{}, fmt.Errorf("action %q needs %s with a boolean failed field", state.Action, resultVariable)
		}
		switch {
		case !action.ReturnsValue && !action.ReturnsError:
			return fixtureStep{}, fmt.Errorf("action %q has an expected result but Go method has no returns", state.Action)
		case *raw.Failed && !action.ReturnsError:
			return fixtureStep{}, fmt.Errorf("action %q models failure but Go method returns no error", state.Action)
		}
		step.Result = &fixtureResult{Failed: *raw.Failed}
		if action.ReturnsValue && !*raw.Failed {
			expected, err := fixtureValue(raw.Value)
			if err != nil {
				return fixtureStep{}, fmt.Errorf("action %q result: %w", state.Action, err)
			}
			step.Result.Value = expected
		}
	}
	fields := len(state.Variables)
	if hasResult {
		fields--
	}
	if len(step.Want) != fields {
		return fixtureStep{}, errors.New("recorded state includes variables without Go field bindings")
	}
	return step, nil
}

//go:embed replay.gotmpl
var replaySource string

//go:embed replay_values.gotmpl
var replayValues string

var replayTemplate = template.Must(template.New("replay").Funcs(template.FuncMap{
	"quote": strconv.Quote,
	"tag": func(name string) string {
		tag := "json:" + strconv.Quote(name)
		if strings.ContainsRune(tag, '`') {
			return strconv.Quote(tag)
		}
		return "`" + tag + "`"
	},
}).Parse(replaySource + "{{if .Compound}}" + replayValues + "{{end}}"))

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
