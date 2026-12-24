#!/bin/bash
# internal/cut 每个用例单独一个进程跑（有用例会崩溃，放一起会连累后面的）。用法 bash each.sh <core-engine 目录> <输出目录> <同时几个>
cd "$1/internal/cut" && mkdir -p "$2" && O=$(cd "$2" && pwd) && go test -c -o "$O/cut.test" . || exit 1
"$O/cut.test" -test.list '.*' | grep ^Test > "$O/list"; export O
xargs -P "$3" -I{} sh -c '"$O/cut.test" -test.timeout 10m -test.run "^{}\$" > "$O/{}.log" 2>&1 && echo "PASS {}" || echo "FAIL {}"' < "$O/list" > "$O/result.tmp"; sort "$O/result.tmp" > "$O/result"
