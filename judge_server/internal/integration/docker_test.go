package integration

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"judge_server/internal/compiler"
	"judge_server/internal/evaluator"
	"judge_server/internal/executor"
	"judge_server/internal/model"
	"judge_server/internal/sandbox"
)

// 실제 Docker를 쓰는 검증은 명시적으로 켠다. 일반 단위 테스트는 데몬을 요구하지 않는다.
func requireDocker(t *testing.T) string {
	t.Helper()
	if os.Getenv("OJ_DOCKER_TESTS") != "1" {
		t.Skip("set OJ_DOCKER_TESTS=1 and OJ_SUPERVISOR_PATH to run Linux Docker integration tests")
	}
	path := os.Getenv("OJ_SUPERVISOR_PATH")
	if path == "" {
		t.Fatal("OJ_SUPERVISOR_PATH is required for Docker integration tests")
	}
	return path
}

func compiled(t *testing.T, language, source string, memory int) (string, model.CompileResult) {
	t.Helper()
	path := requireDocker(t)
	s := sandbox.New()
	work := filepath.Join(t.TempDir(), "source")
	sandboxLanguage := language
	if language == "Python" {
		sandboxLanguage = "python"
	}
	box, err := s.Create(model.SandboxRequest{
		Language: sandboxLanguage, WorkDir: work, SupervisorPath: path,
		MemoryLimitsMb: memory, ProcessLimits: 64,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Cleanup(box.ContainerId, work); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if output, err := s.BuildStartCommand(ctx, box.ContainerId).CombinedOutput(); err != nil {
		t.Fatalf("start: %v: %s", err, output)
	}
	result, err := compiler.New().Compile(model.CompileRequest{
		Language: language, Source: source, WorkDir: work, ContainerID: box.ContainerId,
	})
	if err != nil || !result.Success {
		t.Fatalf("compile: %v, success=%v, stderr=%s", err, result.Success, result.Stderr)
	}
	return box.ContainerId, result
}

func execute(t *testing.T, id string, compiled model.CompileResult, limit time.Duration, input string) model.ExecuteResult {
	t.Helper()
	result, err := executor.New().Execute(model.ExecuteRequest{
		ContainerID: id, Command: compiled.Command, Args: compiled.Args, WorkDir: compiled.WorkDir,
		TimeLimit: limit, Stdin: input, OutputLimitBytes: 4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestDockerLanguagesAndSubsecondLimit(t *testing.T) {
	for _, sample := range []struct{ language, source string }{
		{"C", "#include <stdio.h>\nint main(void){int a,b;scanf(\"%d%d\",&a,&b);printf(\"%d\\n\",a+b);}"},
		{"C++", "#include <iostream>\nint main(){int a,b;std::cin>>a>>b;std::cout<<a+b<<'\\n';}"},
		{"Python", "a,b=map(int,input().split()); print(a+b)"},
		{"Java", "import java.util.Scanner; public class Main { public static void main(String[] a){Scanner s=new Scanner(System.in);System.out.println(s.nextInt()+s.nextInt());}}"},
	} {
		t.Run(sample.language, func(t *testing.T) {
			id, program := compiled(t, sample.language, sample.source, 512)
			result := execute(t, id, program, 500*time.Millisecond, "1 2\n")
			if result.Stdout != "3\n" || result.ExitCode != 0 || result.TimeOut || result.OOMKilled {
				t.Fatalf("unexpected execution result: %+v", result)
			}
		})
	}
}

func TestDockerTerminationReasons(t *testing.T) {
	for _, sample := range []struct {
		name, source string
		timeout      bool
		signal, code int
	}{
		{"normal-loop", "int main(void){for(;;){}}", true, 15, -1},
		{"ignore-term", "#include <signal.h>\nint main(void){signal(SIGTERM,SIG_IGN);for(;;){}}", true, 9, -1},
		{"self-kill", "#include <signal.h>\nint main(void){raise(SIGKILL);}", false, 9, -1},
		{"exit-137", "int main(void){return 137;}", false, 0, 137},
		{"exit-124", "int main(void){return 124;}", false, 0, 124},
	} {
		t.Run(sample.name, func(t *testing.T) {
			id, program := compiled(t, "C", sample.source, 128)
			result := execute(t, id, program, 150*time.Millisecond, "")
			if result.TimeOut != sample.timeout || result.OOMKilled || result.Signal != sample.signal || result.ExitCode != sample.code {
				t.Fatalf("unexpected termination: %+v", result)
			}
		})
	}
}

func TestDockerMemoryAndOutputLimits(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		id, program := compiled(t, "Python", "blocks=[]\nwhile True: blocks.append(bytearray(1024*1024))", 128)
		result := execute(t, id, program, 5*time.Second, "")
		if !result.OOMKilled || result.TimeOut {
			t.Fatalf("OOM must be identified independently of timeout: %+v", result)
		}
	})
	t.Run("output", func(t *testing.T) {
		id, program := compiled(t, "Python", "print('x'*20000)", 128)
		result := execute(t, id, program, 2*time.Second, "")
		if !result.OutputLimitExceeded || len(result.Stdout) > 4096 {
			t.Fatalf("output was not bounded: %+v", result)
		}
	})
}

func TestDockerStorageAndSupervisorProtection(t *testing.T) {
	// 자식은 호스트 소스·Docker 설정·감독 메타데이터에 쓸 수 없어야 한다.
	source := `import errno,os
assert os.getuid()==65534 and os.getgid()==65534 and os.getgroups()==[]
status=dict(line.split(':',1) for line in open('/proc/self/status') if ':' in line)
assert int(status['CapEff'].strip(),16)==0 and status['NoNewPrivs'].strip()=='1'
for name in ['/source/main.py','/etc/hosts','/etc/hostname','/etc/resolv.conf','/run/oj/forged.json','/usr/forged']:
    try:
        with open(name,'w') as f: f.write('forged')
        raise AssertionError('writable: '+name)
    except OSError as e:
        assert e.errno in (errno.EROFS,errno.EACCES,errno.EPERM), (name,e)
try:
    os.kill(os.getppid(),9)
    raise AssertionError('supervisor could be killed')
except PermissionError: pass
for folder,megabytes in [('/work',65),('/tmp',17)]:
    try:
        with open(folder+'/large','wb',buffering=0) as f:
            for i in range(megabytes): f.write(b'x'*(1024*1024))
        raise AssertionError('unbounded storage: '+folder)
    except OSError as e: assert e.errno == errno.ENOSPC, e
    finally: os.unlink(folder+'/large')
created=[]
try:
    for i in range(9000):
        name='/work/empty-'+str(i)
        with open(name,'wb'): pass
        created.append(name)
    raise AssertionError('unbounded inode count')
except OSError as e: assert e.errno == errno.ENOSPC, e
finally:
    for name in created: os.unlink(name)
print('storage-protected')
`
	id, program := compiled(t, "Python", source, 256)
	result := execute(t, id, program, 5*time.Second, "")
	if result.ExitCode != 0 || result.TimeOut || result.OOMKilled || !strings.Contains(result.Stdout, "storage-protected") {
		t.Fatalf("storage protection failed: %+v", result)
	}
}

func TestDockerDetachedChildrenDoNotSurviveNextCase(t *testing.T) {
	// setsid로 그룹을 벗어난 후손도 감독기가 회수한 뒤 다음 케이스를 시작해야 한다.
	source := `import os,subprocess
name='/work/child.pid'
if not os.path.exists(name):
    child=subprocess.Popen(['sleep','30'],start_new_session=True,stdin=subprocess.DEVNULL,stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
    with open(name,'w') as f: f.write(str(child.pid))
    print('spawned')
else:
    pid=int(open(name).read())
    try:
        os.kill(pid,0)
        raise AssertionError('detached child survived')
    except ProcessLookupError: print('cleaned')
`
	id, program := compiled(t, "Python", source, 128)
	for _, expected := range []string{"spawned\n", "cleaned\n"} {
		result := execute(t, id, program, 2*time.Second, "")
		if result.ExitCode != 0 || result.Stdout != expected {
			t.Fatalf("descendant cleanup failed: %+v, expected=%q", result, expected)
		}
	}
}

func TestDockerEvaluatorUsesStructuredCauses(t *testing.T) {
	for _, sample := range []struct{ name, source, verdict string }{
		{"accepted", "print(3)", "AC"},
		{"wrong", "print(4)", "WA"},
		{"runtime", "raise RuntimeError('user error')", "RE"},
		{"forced-timeout", "import signal\nsignal.signal(signal.SIGTERM,signal.SIG_IGN)\nwhile True: pass", "TLE"},
		{"memory", "blocks=[]\nwhile True: blocks.append(bytearray(1024*1024))", "MLE"},
	} {
		t.Run(sample.name, func(t *testing.T) {
			id, program := compiled(t, "Python", sample.source, 128)
			root := t.TempDir()
			for _, dir := range []string{"input", "output"} {
				if err := os.MkdirAll(filepath.Join(root, "data/problems/7", dir), 0755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(root, "data/problems/7/input/1"), nil, 0644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "data/problems/7/output/1"), []byte("3\n"), 0644); err != nil {
				t.Fatal(err)
			}
			limit := 300 * time.Millisecond
			if sample.verdict == "MLE" {
				limit = 5 * time.Second
			}
			result, err := evaluator.New(root).Evaluate(model.EvaluateRequest{ProblemID: 7}, model.ExecutionConfig{
				ContainerID: id, Command: program.Command, Args: program.Args, WorkDir: program.WorkDir,
				TimeLimit: limit, OutputLimitBytes: 4096,
			})
			if err != nil || result.Verdict != sample.verdict {
				t.Fatalf("verdict=%s, want=%s, error=%v", result.Verdict, sample.verdict, err)
			}
		})
	}
}
