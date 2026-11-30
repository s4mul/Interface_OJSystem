package compiler

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"judge_server/internal/model"
)

// 실제 Docker나 호스트 컴파일러 없이 호출 경계와 오류 분류를 검증한다.
// 복사한 테스트 바이너리만 가짜 docker로 동작하므로 외부 서비스를 사용하지 않는다.
func TestMain(m *testing.M) {
	if os.Getenv("OJ_COMPILER_HELPER") == "1" {
		args := os.Args[1:]
		data, _ := json.Marshal(args)
		file, err := os.OpenFile(os.Getenv("OJ_COMPILER_ARGS"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			os.Exit(98)
		}
		_, _ = file.Write(append(data, '\n'))
		_ = file.Close()
		copying := len(args) > 4 && args[4] == "cp"
		switch os.Getenv("OJ_COMPILER_MODE") {
		case "copy-error":
			if copying {
				_, _ = os.Stderr.WriteString("copy failed")
				os.Exit(1)
			}
		case "syntax-error":
			if !copying {
				_, _ = os.Stderr.WriteString("syntax error")
				os.Exit(1)
			}
		case "docker-error":
			if !copying {
				_, _ = os.Stderr.WriteString("Error response from daemon: unavailable")
				os.Exit(1)
			}
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeDocker(t *testing.T, mode string) string {
	t.Helper()
	dir := t.TempDir()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(executable)
	if err != nil {
		t.Fatal(err)
	}
	name := "docker"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0755); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(dir, "args.jsonl")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("OJ_COMPILER_HELPER", "1")
	t.Setenv("OJ_COMPILER_ARGS", trace)
	t.Setenv("OJ_COMPILER_MODE", mode)
	return trace
}

func readCalls(t *testing.T, filename string) [][]string {
	t.Helper()
	data, err := os.ReadFile(filename)
	if err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var args []string
		if err := json.Unmarshal([]byte(line), &args); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, args)
	}
	return calls
}

func TestCompileLanguagesUseReadOnlySourceAndUnprivilegedWorkDir(t *testing.T) {
	for _, item := range []struct {
		language, filename, compiler, command string
		args                                  []string
	}{
		{"C", "main.c", "gcc", "/work/main", nil},
		{"C++", "main.cpp", "g++", "/work/main", nil},
		{"Java", "Main.java", "javac", "java", []string{"Main"}},
		{"Python", "main.py", "python3", "python3", []string{"main.py"}},
	} {
		t.Run(item.language, func(t *testing.T) {
			trace := fakeDocker(t, "success")
			work := t.TempDir()
			source := "source text; $(this-is-not-a-shell-command)"
			result, err := New().Compile(model.CompileRequest{Language: item.language, Source: source, WorkDir: work, ContainerID: "unit-container"})
			if err != nil || !result.Success {
				t.Fatalf("Compile: result=%+v error=%v", result, err)
			}
			if result.WorkDir != "/work" || result.Command != item.command || !reflect.DeepEqual(result.Args, item.args) {
				t.Fatalf("unexpected execution configuration: %+v", result)
			}
			stored, err := os.ReadFile(filepath.Join(work, item.filename))
			if err != nil || string(stored) != source {
				t.Fatalf("host source: %q %v", stored, err)
			}
			calls := readCalls(t, trace)
			copyArgs := []string{"exec", "--user", "65534:65534", "unit-container", "cp", "--", "/source/" + item.filename, "/work/" + item.filename}
			if len(calls) != 2 || !reflect.DeepEqual(calls[0], copyArgs) {
				t.Fatalf("expected source copy followed by compilation, got %v", calls)
			}
			compilePrefix := []string{"exec", "--user", "65534:65534", "-w", "/work", "unit-container", item.compiler}
			if len(calls[1]) < len(compilePrefix) || !reflect.DeepEqual(calls[1][:len(compilePrefix)], compilePrefix) {
				t.Fatalf("privileged or misplaced compilation: %v", calls[1])
			}
			if strings.Contains(strings.Join(calls[1], " "), source) {
				t.Fatal("source text leaked into command arguments")
			}
		})
	}
}

func TestCompileSyntaxErrorsAreNotSystemErrorsForAllLanguages(t *testing.T) {
	for _, language := range []string{"C", "C++", "Java", "Python"} {
		t.Run(language, func(t *testing.T) {
			fakeDocker(t, "syntax-error")
			result, err := New().Compile(model.CompileRequest{Language: language, Source: "invalid", WorkDir: t.TempDir(), ContainerID: "unit-container"})
			if err != nil || result.Success || result.Stderr != "syntax error" {
				t.Fatalf("expected compiler failure, got %+v %v", result, err)
			}
		})
	}
}

func TestCompileDockerFailureRemainsSystemErrorForAllLanguages(t *testing.T) {
	for _, language := range []string{"C", "C++", "Java", "Python"} {
		t.Run(language, func(t *testing.T) {
			fakeDocker(t, "docker-error")
			result, err := New().Compile(model.CompileRequest{Language: language, Source: "source", WorkDir: t.TempDir(), ContainerID: "unit-container"})
			if err == nil || result.Success || !strings.Contains(err.Error(), "docker execution failed") {
				t.Fatalf("expected system error, got %+v %v", result, err)
			}
		})
	}
}

func TestSourceCopyFailureDoesNotInvokeCompiler(t *testing.T) {
	trace := fakeDocker(t, "copy-error")
	result, err := New().Compile(model.CompileRequest{Language: "Python", Source: "source", WorkDir: t.TempDir(), ContainerID: "unit-container"})
	if err == nil || result.Success || !strings.Contains(err.Error(), "copy source") {
		t.Fatalf("expected copy system error, got %+v %v", result, err)
	}
	if calls := readCalls(t, trace); len(calls) != 1 {
		t.Fatalf("compiler ran after failed copy: %v", calls)
	}
}

func TestCompileRejectsMissingContainerAndUnsupportedLanguage(t *testing.T) {
	for _, request := range []model.CompileRequest{
		{Language: "C", Source: "source", WorkDir: t.TempDir()},
		{Language: "Ruby", Source: "source", WorkDir: t.TempDir(), ContainerID: "unit-container"},
	} {
		if result, err := New().Compile(request); err == nil || result.Success {
			t.Fatalf("invalid request accepted: %+v %v", result, err)
		}
	}
}

func TestCompilerOutputIsBoundedWhenCopiedFromReader(t *testing.T) {
	var output compilerOutput
	written, err := io.Copy(&output, strings.NewReader(strings.Repeat("x", compilerOutputLimitBytes+8192)))
	if err != nil || written != compilerOutputLimitBytes+8192 || len(output.String()) != compilerOutputLimitBytes {
		t.Fatalf("unbounded or incomplete drain: written=%d stored=%d err=%v", written, len(output.String()), err)
	}
}

func TestBuildFileUsesLanguageSelectedFileNames(t *testing.T) {
	for _, item := range []struct{ language, filename string }{{"C", "main.c"}, {"C++", "main.cpp"}, {"Java", "Main.java"}, {"Python", "main.py"}} {
		t.Run(item.language, func(t *testing.T) {
			work := t.TempDir()
			file, err := buildFile(model.CompileRequest{Language: item.language, Source: "exact source\n", WorkDir: work})
			if err != nil || file != filepath.Join(work, item.filename) {
				t.Fatalf("unexpected source path: %q %v", file, err)
			}
			if data, err := os.ReadFile(file); err != nil || string(data) != "exact source\n" {
				t.Fatalf("source changed: %q %v", data, err)
			}
		})
	}
}
