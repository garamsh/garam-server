// Package yjs implements document.Engine by running the Yjs reference
// implementation inside goja, a JavaScript engine written in Go, so the
// platform stays pure Go and merges by the editor's own rules, as the
// desktop does (ADR-0338, ADR-0228). The script is engine.gen.js, which
// platform/yjs builds.
package yjs

import (
	crand "crypto/rand"
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
	"sync"

	"github.com/dop251/goja"

	"github.com/garamsh/garam-server/platform/internal/document"
	"github.com/garamsh/garam/lib/errorx"
)

//go:embed engine.gen.js
var bundle string

// Engine is one goja runtime holding the bundle. A runtime runs one
// call at a time, so every call holds mu: the process's Yjs work runs
// one call after another (ADR-0338 decision 2).
type Engine struct {
	mu  sync.Mutex
	vm  *goja.Runtime
	fns map[string]goja.Callable
}

var _ document.Engine = (*Engine)(nil)

// functions are the functions the bundle defines on globalThis.engine.
var functions = []string{"open", "close", "apply", "pending", "state", "stateVector", "diff", "text", "edit", "breaks", "takeBack", "idsAt", "offsetsOf"}

// New loads the bundle into a fresh runtime.
func New() (*Engine, error) {
	vm := goja.New()
	// lib0, which Yjs makes client identifiers with, reads the Web
	// Crypto API, which goja does not provide.
	webCrypto := vm.NewObject()
	if err := webCrypto.Set("getRandomValues", func(call goja.FunctionCall) goja.Value {
		arg := call.Argument(0)
		_, _ = crand.Read(bytesOf(vm, arg))
		return arg
	}); err != nil {
		return nil, errorx.Wrap(err, "yjs engine", errorx.KindInternal)
	}
	if err := vm.Set("crypto", webCrypto); err != nil {
		return nil, errorx.Wrap(err, "yjs engine", errorx.KindInternal)
	}
	if _, err := vm.RunString(bundle); err != nil {
		return nil, errorx.Wrap(err, "yjs engine: load the bundle", errorx.KindInternal)
	}
	obj := vm.Get("engine")
	if obj == nil || goja.IsUndefined(obj) {
		return nil, errorx.New(errorx.KindInternal, "yjs engine: the bundle defines no engine")
	}
	e := &Engine{vm: vm, fns: map[string]goja.Callable{}}
	for _, name := range functions {
		fn, ok := goja.AssertFunction(obj.ToObject(vm).Get(name))
		if !ok {
			return nil, errorx.New(errorx.KindInternal, "yjs engine: the bundle defines no "+name)
		}
		e.fns[name] = fn
	}
	return e, nil
}

// Open implements document.Engine.
func (e *Engine) Open(state []byte) (document.LiveDoc, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	v, err := e.u8(state)
	if err != nil {
		return nil, err
	}
	h, err := e.call("open", v)
	if err != nil {
		return nil, err
	}
	return &content{e: e, handle: h}, nil
}

// TakeBack implements document.Engine.
func (e *Engine) TakeBack(state []byte, updates [][]byte, mine []bool) ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	from, err := e.u8(state)
	if err != nil {
		return nil, err
	}
	replayed := make([]any, len(updates))
	for i, u := range updates {
		if replayed[i], err = e.u8(u); err != nil {
			return nil, err
		}
	}
	v, err := e.call("takeBack", from, e.vm.NewArray(replayed...), e.vm.ToValue(mine))
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), bytesOf(e.vm, v)...), nil
}

// call runs one bundle function. A JavaScript exception is the input's
// fault: the bundle throws on bytes Yjs cannot decode and on a delta
// past the content, and on nothing else it is handed.
func (e *Engine) call(name string, args ...goja.Value) (goja.Value, error) {
	v, err := e.fns[name](goja.Undefined(), args...)
	if err != nil {
		return nil, errorx.Wrap(err, "yjs "+name, errorx.KindInvalidArgument)
	}
	return v, nil
}

// u8 copies b into a new Uint8Array, so the script never holds memory
// the caller goes on to change.
func (e *Engine) u8(b []byte) (goja.Value, error) {
	v, err := e.vm.New(e.vm.Get("Uint8Array"), e.vm.ToValue(e.vm.NewArrayBuffer(append([]byte(nil), b...))))
	if err != nil {
		return nil, errorx.Wrap(err, "yjs engine: Uint8Array", errorx.KindInternal)
	}
	return v, nil
}

// bytesOf is the memory a Uint8Array views, shared with the script.
func bytesOf(vm *goja.Runtime, v goja.Value) []byte {
	o := v.ToObject(vm)
	buf, ok := o.Get("buffer").Export().(goja.ArrayBuffer)
	if !ok {
		return nil
	}
	off, n := o.Get("byteOffset").ToInteger(), o.Get("byteLength").ToInteger()
	return buf.Bytes()[off : off+n]
}

// content is a document held open in the engine.
type content struct {
	e      *Engine
	handle goja.Value
}

func (c *content) Apply(update []byte) error {
	c.e.mu.Lock()
	defer c.e.mu.Unlock()
	v, err := c.e.u8(update)
	if err != nil {
		return err
	}
	_, err = c.e.call("apply", c.handle, v)
	return err
}

func (c *content) State() ([]byte, error) {
	c.e.mu.Lock()
	defer c.e.mu.Unlock()
	v, err := c.e.call("state", c.handle)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), bytesOf(c.e.vm, v)...), nil
}

func (c *content) StateVector() ([]byte, error) {
	c.e.mu.Lock()
	defer c.e.mu.Unlock()
	v, err := c.e.call("stateVector", c.handle)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), bytesOf(c.e.vm, v)...), nil
}

func (c *content) Pending() (bool, error) {
	c.e.mu.Lock()
	defer c.e.mu.Unlock()
	v, err := c.e.call("pending", c.handle)
	if err != nil {
		return false, err
	}
	return v.ToBoolean(), nil
}

func (c *content) Diff(vector []byte) ([]byte, error) {
	c.e.mu.Lock()
	defer c.e.mu.Unlock()
	sv, err := c.e.u8(vector)
	if err != nil {
		return nil, err
	}
	v, err := c.e.call("diff", c.handle, sv)
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), bytesOf(c.e.vm, v)...), nil
}

func (c *content) Text() (string, error) {
	c.e.mu.Lock()
	defer c.e.mu.Unlock()
	v, err := c.e.call("text", c.handle)
	if err != nil {
		return "", err
	}
	return v.String(), nil
}

func (c *content) Breaks() ([]string, error) {
	c.e.mu.Lock()
	defer c.e.mu.Unlock()
	v, err := c.e.call("breaks", c.handle)
	if err != nil {
		return nil, err
	}
	return strings.Fields(v.String()), nil
}

func (c *content) IDs(offsets []int) ([]string, error) {
	c.e.mu.Lock()
	defer c.e.mu.Unlock()
	if len(offsets) == 0 {
		return nil, nil
	}
	at := make([]string, len(offsets))
	for i, o := range offsets {
		at[i] = strconv.Itoa(o)
	}
	v, err := c.e.call("idsAt", c.handle, c.e.vm.ToValue(strings.Join(at, " ")))
	if err != nil {
		return nil, err
	}
	return strings.Fields(v.String()), nil
}

func (c *content) Offsets(ends []string) ([]int, error) {
	c.e.mu.Lock()
	defer c.e.mu.Unlock()
	if len(ends) == 0 {
		return nil, nil
	}
	v, err := c.e.call("offsetsOf", c.handle, c.e.vm.ToValue(strings.Join(ends, " ")))
	if err != nil {
		return nil, err
	}
	out := make([]int, 0, len(ends))
	for _, at := range strings.Fields(v.String()) {
		n, err := strconv.Atoi(at)
		if err != nil {
			return nil, errorx.Wrap(err, "yjs offsetsOf", errorx.KindInternal)
		}
		out = append(out, n)
	}
	return out, nil
}

func (c *content) Edit(delta []document.Op) ([]byte, error) {
	raw, err := json.Marshal(delta)
	if err != nil {
		return nil, errorx.Wrap(err, "yjs edit", errorx.KindInternal)
	}
	c.e.mu.Lock()
	defer c.e.mu.Unlock()
	v, err := c.e.call("edit", c.handle, c.e.vm.ToValue(string(raw)))
	if err != nil {
		return nil, err
	}
	return append([]byte(nil), bytesOf(c.e.vm, v)...), nil
}

func (c *content) Close() {
	c.e.mu.Lock()
	defer c.e.mu.Unlock()
	_, _ = c.e.call("close", c.handle)
}
