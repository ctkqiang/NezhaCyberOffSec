package main

import (
	"flag"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestParseArgsTable(t *testing.T) {
	cases := []struct {
		name        string
		args        []string
		wantGrpc    string
		wantRun     string
		wantConfirm bool
		wantNArg    int
		wantArgs    []string
		wantErr     string
	}{
		{
			name:     "flags before positional",
			args:     []string{"--grpc", "127.0.0.1:19090", "coverage"},
			wantGrpc: "127.0.0.1:19090",
			wantNArg: 1,
			wantArgs: []string{"coverage"},
		},
		{
			name:     "flags after positional",
			args:     []string{"coverage", "--run", "run-1", "--grpc", "127.0.0.1:19090"},
			wantGrpc: "127.0.0.1:19090",
			wantRun:  "run-1",
			wantNArg: 1,
			wantArgs: []string{"coverage"},
		},
		{
			name:     "flags interspersed between positionals",
			args:     []string{"run-1", "--grpc", "engine:9090", "step-1"},
			wantGrpc: "engine:9090",
			wantNArg: 2,
			wantArgs: []string{"run-1", "step-1"},
		},
		{
			name:        "bool flag followed by positional",
			args:        []string{"--confirm", "run-1"},
			wantConfirm: true,
			wantNArg:    1,
			wantArgs:    []string{"run-1"},
		},
		{
			name:     "equals form flags",
			args:     []string{"--run=r1", "--grpc=host:1", "findings"},
			wantGrpc: "host:1",
			wantRun:  "r1",
			wantNArg: 1,
			wantArgs: []string{"findings"},
		},
		{
			name:     "single dash flag",
			args:     []string{"-run", "r2", "timeline"},
			wantRun:  "r2",
			wantNArg: 1,
			wantArgs: []string{"timeline"},
		},
		{
			name:     "double dash stops flag parsing",
			args:     []string{"coverage", "--", "--run"},
			wantNArg: 2,
			wantArgs: []string{"coverage", "--run"},
		},
		{
			name:     "no arguments",
			args:     nil,
			wantNArg: 0,
			wantArgs: nil,
		},
		{
			name:    "missing value for value flag",
			args:    []string{"coverage", "--run"},
			wantErr: "参数 --run 缺少取值",
		},
		{
			name:    "missing value for trailing grpc flag",
			args:    []string{"--run", "r1", "--grpc"},
			wantErr: "参数 --grpc 缺少取值",
		},
		{
			name:    "unknown flag",
			args:    []string{"coverage", "--bogus"},
			wantErr: "flag provided but not defined",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := flag.NewFlagSet("test", flag.ContinueOnError)
			fs.SetOutput(io.Discard)
			grpcAddr := fs.String("grpc", "", "gRPC 地址")
			runID := fs.String("run", "", "运行 ID")
			confirm := fs.Bool("confirm", false, "确认")
			err := parseArgs(fs, tc.args)
			if tc.wantErr != "" {
				if err == nil {
					t.Fatalf("期望错误包含 %q，实际未返回错误", tc.wantErr)
				}
				if !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("错误信息不匹配：期望包含 %q，实际为 %q", tc.wantErr, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("解析参数失败：%v", err)
			}
			if *grpcAddr != tc.wantGrpc {
				t.Errorf("--grpc 取值错误：期望 %q，实际 %q", tc.wantGrpc, *grpcAddr)
			}
			if *runID != tc.wantRun {
				t.Errorf("--run 取值错误：期望 %q，实际 %q", tc.wantRun, *runID)
			}
			if *confirm != tc.wantConfirm {
				t.Errorf("--confirm 取值错误：期望 %v，实际 %v", tc.wantConfirm, *confirm)
			}
			if fs.NArg() != tc.wantNArg {
				t.Fatalf("位置参数数量错误：期望 %d，实际 %d（%v）", tc.wantNArg, fs.NArg(), fs.Args())
			}
			if tc.wantArgs == nil {
				if fs.NArg() != 0 {
					t.Errorf("期望无位置参数，实际 %v", fs.Args())
				}
				return
			}
			if !reflect.DeepEqual(fs.Args(), tc.wantArgs) {
				t.Errorf("位置参数错误：期望 %v，实际 %v", tc.wantArgs, fs.Args())
			}
		})
	}
}
