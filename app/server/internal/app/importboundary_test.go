package app_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// 本文件把「领域骨架 + 域内分层」从文档约定变成编译期之外的门禁：
// 目录结构本身不阻止一个域 import 上层域，只有这条静态检查会。
//
// 规则来源：openspec/specs/layered-architecture 的
// 「域间依赖方向由编译期边界强制」要求（change 2026-11-09-backend-domain-consolidation）。

const modulePrefix = "feedchamber/internal/"

// relImportPath 把工作目录相对的 .go 文件路径转成 internal/ 之后的包相对路径。
// 测试跑在 app/server 下，遍历根是 "../.."。
func relImportPath(file string) string {
	p := filepath.ToSlash(file)
	for _, prefix := range []string{"../../", "./"} {
		if rest, ok := strings.CutPrefix(p, prefix); ok {
			p = rest
			break
		}
	}
	p = strings.TrimPrefix(p, "internal/")
	return filepath.ToSlash(filepath.Dir(p))
}

// 域按依赖方向从低到高排列：低序号域 MUST NOT import 高序号域。
var domainOrder = []string{"core", "identity", "growth", "engagement", "content", "ops"}

func rank(d string) int {
	for i, x := range domainOrder {
		if x == d {
			return i
		}
	}
	return -1
}

// domainOf 把包路径解析成域名，非域路径返回 ""。
func domainOf(importPath string) string {
	rest, ok := strings.CutPrefix(importPath, modulePrefix)
	if !ok {
		return ""
	}
	first, _, _ := strings.Cut(rest, "/")
	if rank(first) >= 0 {
		return first
	}
	return ""
}

// layerOf 返回该包路径的层（service / handler），非域内包返回 ""。
func layerOf(importPath string) string {
	rest, ok := strings.CutPrefix(importPath, modulePrefix)
	if !ok {
		return ""
	}
	parts := strings.Split(rest, "/")
	if len(parts) < 2 || rank(parts[0]) < 0 {
		return ""
	}
	return parts[1]
}

func TestDomainImportDirection(t *testing.T) {
	root := "../.."
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fromPkg := modulePrefix + relImportPath(path)
		fromDomain := domainOf(fromPkg)
		fromLayer := layerOf(fromPkg)

		f, perr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if perr != nil {
			t.Fatalf("%s: parse: %v", path, perr)
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			toDomain := domainOf(p)
			if toDomain == "" || fromDomain == "" {
				continue
			}
			// 同域：不限制（域内分层由下面的规则管）
			if toDomain == fromDomain {
				continue
			}
			// 合法方向：高序号域依赖低序号域（content 用 growth，growth 用 core）。
			// 违规：低序号域反过来依赖高序号域（core 用 content）。
			if rank(fromDomain) < rank(toDomain) {
				t.Errorf("%s: 域 %q 反向依赖了更高序号的域 %q（规则 R1）: %s",
					path, fromDomain, toDomain, p)
			}
			// R2：service 层 MUST NOT import 任何 handler 层
			if fromLayer == "service" && layerOf(p) == "handler" {
				t.Errorf("%s: service 层 import 了 handler 层 %q（规则 R2）", path, p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestHandlerNeverImportsRepository 锁住 R3：
// HTTP 层不允许直接触达数据访问或 ORM，唯一豁免是 /health 探针的基础设施句柄
// ——它读的是 db.Store 而不是 repository。
func TestHandlerNeverImportsRepository(t *testing.T) {
	root := "../.."
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		if strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel := relImportPath(path)
		pkg := modulePrefix + rel
		if layerOf(pkg) != "handler" {
			return nil
		}
		f, perr := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if perr != nil {
			t.Fatalf("%s: parse: %v", path, perr)
		}
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if p == modulePrefix+"repository" || p == modulePrefix+"db" {
				t.Errorf("%s: handler 层 import 了 %q（规则 R3）", path, p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
