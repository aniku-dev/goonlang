package runtime

import "fmt"

// Environment is a lexical scope. Assign updates the nearest existing binding
// (so a closure can update captured state) and creates a new binding otherwise.
type Environment struct {
	Values     map[string]Value
	Consts     map[string]bool
	Parent     *Environment
	ModulePath string
}

func NewEnvironment(parent *Environment, modulePath string) *Environment {
	return &Environment{Values: map[string]Value{}, Consts: map[string]bool{}, Parent: parent, ModulePath: modulePath}
}

func (e *Environment) Define(name string, value Value, constant bool) {
	e.Values[name] = value
	if constant {
		e.Consts[name] = true
	}
}

func (e *Environment) Get(name string) (Value, bool) {
	if value, ok := e.Values[name]; ok {
		return value, true
	}
	if e.Parent != nil {
		return e.Parent.Get(name)
	}
	return nil, false
}

func (e *Environment) Assign(name string, value Value) error {
	if _, ok := e.Values[name]; ok {
		if e.Consts[name] {
			return fmt.Errorf("cannot reassign constant %q", name)
		}
		e.Values[name] = value
		return nil
	}
	if e.Parent != nil {
		if _, exists := e.Parent.Get(name); exists {
			return e.Parent.Assign(name, value)
		}
	}
	e.Values[name] = value
	return nil
}
