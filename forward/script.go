package forward

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
)

func compileScript(code string) (*goja.Program, error) {
	ast, err := goja.Parse("route.js", "(function(){\n"+code+"\n})()", parser.WithDisableSourceMaps)
	if err != nil {
		return nil, err
	}
	return goja.CompileAST(ast, true)
}

// 只共享编译结果。每次判断的全局变量、连接信息和中断状态互相独立。
func (s *step) runScript(ctx context.Context, c *input) (string, error) {
	vm := goja.New()
	stop := context.AfterFunc(ctx, func() { vm.Interrupt(ctx.Err()) })
	defer stop()
	vm.Set("sourceIP", c.source)
	vm.Set("listenPort", c.port)
	vm.Set("target", c.target)
	vm.Set("host", c.host)
	vm.Set("peek", func(n int) (string, error) {
		data, err := c.peek(n)
		return string(data), err
	})
	vm.Set("hex", func(n int) (string, error) {
		data, err := c.peek(n)
		return strings.ToUpper(hex.EncodeToString(data)), err
	})
	v, err := vm.RunProgram(s.program)
	if err != nil {
		return "", err
	}
	if str, ok := v.(goja.String); ok {
		return str.String(), nil
	}
	if s.Kind == "dynamic" {
		return "", errors.New("JS 动态转发应返回地址字符串，例如 \"127.0.0.1:8080\"")
	}
	if goja.IsUndefined(v) || goja.IsNull(v) {
		return "", nil
	}
	return "", errors.New("JS 应返回分支名称字符串或留空")
}
