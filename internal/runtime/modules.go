// This file owns source-module lookup and caching. A module environment is
// registered before its body executes, which gives import cycles a defined
// outcome instead of recursing forever.
package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"goonlang/internal/syntax/token"
)

func (interpreter *Interpreter) importModule(name string, from *Environment, at token.Token) (*Module, error) {
	if standard, ok := interpreter.stdModules[name]; ok {
		return standard, nil
	}
	path, err := interpreter.resolveModule(name, from.ModulePath)
	if err != nil {
		return nil, runtimeErr(at, err.Error())
	}
	if record, ok := interpreter.modules[path]; ok {
		// Publishing the module record before evaluation makes circular imports
		// terminate and lets the cycle see names initialized so far.
		return record.Module, nil
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return nil, runtimeErr(at, "cannot read module "+name+": "+err.Error())
	}
	moduleEnv := NewEnvironment(interpreter.Globals, path)
	module := &Module{Values: moduleEnv.Values}
	record := &moduleRecord{Module: module, Env: moduleEnv, Loading: true}
	interpreter.modules[path] = record
	if _, err = interpreter.RunSource(path, string(source), moduleEnv); err != nil {
		delete(interpreter.modules, path)
		return nil, err
	}
	record.Loading = false
	return module, nil
}

func (interpreter *Interpreter) resolveModule(name, importer string) (string, error) {
	modulePath := filepath.FromSlash(strings.ReplaceAll(name, ".", "/"))
	directPath := strings.ReplaceAll(name, ".", string(os.PathSeparator))
	baseDirs := []string{}
	if importer != "" {
		baseDirs = append(baseDirs, filepath.Dir(importer))
	}
	if interpreter.RootDir != "" {
		baseDirs = append(baseDirs, interpreter.RootDir)
	}
	seen := map[string]bool{}
	for _, dir := range baseDirs {
		for _, candidate := range []string{
			filepath.Join(dir, modulePath+".goon"),
			filepath.Join(dir, modulePath, "main.goon"),
			filepath.Join(dir, directPath+".goon"),
			filepath.Join(dir, name+".goon"),
		} {
			abs, err := filepath.Abs(candidate)
			if err != nil || seen[abs] {
				continue
			}
			seen[abs] = true
			if info, statErr := os.Stat(abs); statErr == nil && !info.IsDir() {
				return abs, nil
			}
		}
	}
	return "", fmt.Errorf("module %q was not found next to %s or in %s", name, importer, interpreter.RootDir)
}
