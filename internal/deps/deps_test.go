package deps

import (
	"strings"
	"testing"
)

func graphWith(edges ...Edge) *Graph {
	g := &Graph{Nodes: map[string]*Node{}}
	for _, e := range edges {
		g.ensureNode(e.From, "Go")
		g.ensureNode(e.To, "Go")
		g.Edges = append(g.Edges, e)
	}
	return g
}

func TestFindCyclesDetectsLoop(t *testing.T) {
	g := graphWith(
		Edge{From: "a", To: "b"},
		Edge{From: "b", To: "c"},
		Edge{From: "c", To: "a"},
	)
	cycles := findCycles(g)
	if len(cycles) != 1 {
		t.Fatalf("cycles = %v, want exactly 1", cycles)
	}
	if len(cycles[0]) != 3 {
		t.Errorf("cycle length = %d, want 3", len(cycles[0]))
	}
}

func TestFindCyclesOnAcyclicGraph(t *testing.T) {
	g := graphWith(
		Edge{From: "app", To: "core"},
		Edge{From: "core", To: "util"},
		Edge{From: "app", To: "util"},
	)
	if cycles := findCycles(g); len(cycles) != 0 {
		t.Errorf("cycles = %v, want none", cycles)
	}
}

func TestFindCyclesIgnoresSelfImport(t *testing.T) {
	g := graphWith(Edge{From: "a", To: "b"})
	if cycles := findCycles(g); len(cycles) != 0 {
		t.Errorf("cycles = %v, want none", cycles)
	}
}

func TestMaxDepth(t *testing.T) {
	g := graphWith(
		Edge{From: "a", To: "b"},
		Edge{From: "b", To: "c"},
		Edge{From: "c", To: "d"},
	)
	if got := maxDepth(g); got != 4 {
		t.Errorf("maxDepth = %d, want 4", got)
	}
}

func TestMaxDepthSurvivesCycles(t *testing.T) {
	g := graphWith(Edge{From: "a", To: "b"}, Edge{From: "b", To: "a"})
	if got := maxDepth(g); got < 1 {
		t.Errorf("maxDepth = %d, want a finite value", got)
	}
}

func TestGoImports(t *testing.T) {
	src := `package main

import (
	"fmt"
	"github.com/spf13/cobra"
	alias "github.com/foo/bar"
)

import "os"
`
	got := strings.Join(goImports(src), ",")
	for _, want := range []string{"fmt", "github.com/spf13/cobra", "github.com/foo/bar", "os"} {
		if !strings.Contains(got, want) {
			t.Errorf("goImports missing %q, got %q", want, got)
		}
	}
}

func TestJSImports(t *testing.T) {
	src := `
import React from 'react';
import { render } from "./render.js";
const x = require('lodash');
import('@scope/pkg');
export * from "../shared";
`
	got := strings.Join(jsImports(src), ",")
	for _, want := range []string{"react", "./render.js", "lodash", "@scope/pkg", "../shared"} {
		if !strings.Contains(got, want) {
			t.Errorf("jsImports missing %q, got %q", want, got)
		}
	}
}

func TestPythonImports(t *testing.T) {
	src := `import os
from flask import Flask
from .models import User
from ..pkg.helpers import thing
`
	got := strings.Join(pyImports(src, "app/views.py"), ",")
	for _, want := range []string{"os", "flask", "app.models", "pkg.helpers"} {
		if !strings.Contains(got, want) {
			t.Errorf("pyImports missing %q, got %q", want, got)
		}
	}
}

func TestGoModulePath(t *testing.T) {
	if got, _ := splitExternal("github.com/spf13/cobra", "go"); got != "github.com/spf13/cobra" {
		t.Errorf("splitExternal(go) = %q", got)
	}
	if got, _ := splitExternal("@scope/pkg/sub", "npm"); got != "@scope/pkg" {
		t.Errorf("splitExternal(npm) = %q", got)
	}
	if got, _ := splitExternal("lodash/get", "npm"); got != "lodash" {
		t.Errorf("splitExternal(npm scoped-less) = %q", got)
	}
	if got, _ := splitExternal("django.contrib", "pypi"); got != "django" {
		t.Errorf("splitExternal(pypi) = %q", got)
	}
}

func TestIsUnpinned(t *testing.T) {
	if !isUnpinned("^1.2.3") || !isUnpinned("latest") || !isUnpinned("") {
		t.Error("ranges and empty should count as unpinned")
	}
	if isUnpinned("1.2.3") {
		t.Error("exact version should count as pinned")
	}
}

func TestResolveGoStandardLibrary(t *testing.T) {
	g := &Graph{ModulePath: "github.com/acme/app"}
	_, kind := g.resolve("encoding/json", "internal/x", "Go", nil, nil)
	if kind != kindStdlib {
		t.Errorf("stdlib kind = %v, want stdlib", kind)
	}
	target, kind := g.resolve("github.com/acme/app/internal/x", "cmd", "Go",
		map[string]bool{"internal/x": true}, nil)
	if kind != kindInternal || target != "internal/x" {
		t.Errorf("internal resolve = (%q, %v), want (internal/x, internal)", target, kind)
	}
}

func TestEcosystemFor(t *testing.T) {
	cases := map[string]string{
		"Go": "go", "TypeScript": "npm", "Python": "pypi", "Rust": "cargo", "Java": "jvm",
	}
	for lang, want := range cases {
		if got := ecosystemFor(lang); got != want {
			t.Errorf("ecosystemFor(%q) = %q, want %q", lang, got, want)
		}
	}
}
