package main

import (
	"encoding/json"
	"fmt"
	"github.com/NullifiedSec/potato/internal/application"
	"github.com/NullifiedSec/potato/internal/content/compiler"
	"os"
	"os/exec"
)

func doctor(definition application.Definition) error {
	type check struct {
		Name   string `json:"name"`
		OK     bool   `json:"ok"`
		Detail string `json:"detail"`
	}
	var checks []check
	add := func(name string, err error) {
		c := check{Name: name, OK: err == nil, Detail: "ok"}
		if err != nil {
			c.Detail = err.Error()
		}
		checks = append(checks, c)
	}
	_, err := os.Stat("go.mod")
	add("project root", err)
	_, err = exec.LookPath("go")
	add("Go executable", err)
	_, err = definition.Freeze()
	add("application declaration", err)
	_, err = compiler.MathFingerprint()
	add("math tools", err)
	_, err = compiler.Fingerprint("content/blogs")
	add("content source fingerprint", err)
	_, err = compiler.DocumentationFingerprint("documentation")
	add("documentation source fingerprint", err)
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err = enc.Encode(checks); err != nil {
		return err
	}
	for _, c := range checks {
		if !c.OK {
			return fmt.Errorf("doctor found failed checks")
		}
	}
	return nil
}
