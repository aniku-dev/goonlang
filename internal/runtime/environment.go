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

func (environment *Environment) Define(name string, value Value, constant bool) {
	environment.Values[name] = value
	if constant {
		environment.Consts[name] = true
	}
}

func (environment *Environment) Get(name string) (Value, bool) {
	if value, ok := environment.Values[name]; ok {
		return value, true
	}
	if environment.Parent != nil {
		return environment.Parent.Get(name)
	}
	return nil, false
}

func (environment *Environment) Assign(name string, value Value) error {
	if _, ok := environment.Values[name]; ok {
		if environment.Consts[name] {
			return fmt.Errorf("cannot reassign constant %q", name)
		}
		environment.Values[name] = value
		return nil
	}
	if environment.Parent != nil {
		if _, exists := environment.Parent.Get(name); exists {
			return environment.Parent.Assign(name, value)
		}
	}
	environment.Values[name] = value
	return nil
}
