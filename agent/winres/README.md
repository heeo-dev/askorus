# Windows 리소스

Windows용 `askorus-agent.exe`에 넣는 매니페스트와 아이콘이다(#59, `docs/phase1-plan.md` 29절의 결정 Q).

| 파일 | 내용 |
| --- | --- |
| `askorus-agent.manifest` | 일반 권한(`asInvoker`), 공용 컨트롤 6, Per-Monitor V2 DPI, Windows 10 이상 |
| `askorus-agent.ico` | exe 아이콘. 지금은 앱 아이콘(`docs/brand/icon/askorus-icon.svg`)을 16~256 크기 8장으로 그린 것 |
| `winres.json` | 위 두 파일을 리소스 ID 1로 넣는 목록(`go-winres` 형식) |

## 바꾸는 법

1. 이 폴더의 파일을 고친다.
2. `scripts\make-winres.ps1`을 돌린다. `agent/cmd/askorus-agent/rsrc_windows_amd64.syso`와 `rsrc_windows_arm64.syso`가 새로 생긴다. 아이콘을 브랜드 SVG에서 다시 그리려면 `-Resvg <resvg.exe 경로>`를 준다.
3. 이 폴더의 파일과 `.syso` 둘을 같이 커밋한다.

- `.syso`는 커밋한다. 정식 빌드는 커밋만 꺼낸 깨끗한 사본에서 하므로(`scripts/release.ps1`, #48) 빌드할 때 만들지 않는다. `go build`는 파일 이름의 OS·CPU를 보고 Windows 빌드에만 넣는다.
- 만드는 도구는 `github.com/tc-hib/go-winres`를 버전 고정으로 `go run`한다. 에이전트의 `go.mod`에는 넣지 않는다. 순수 Go(cgo, windres 없음)이고, 같은 입력이면 같은 바이트를 만든다.
- `cmd/askorus-agent`의 `winres_test.go`가 `.syso`가 이 폴더의 지금 파일을 담는지 본다. 이 폴더만 고치고 `.syso`를 다시 만들지 않으면 시험이 실패한다.
- 매니페스트에 관리자 권한(`requireAdministrator`, `highestAvailable`), `uiAccess="true"`, `consoleAllocationPolicy`(결정 U, Windows 11 시험 뒤)를 넣지 않는다. 시험이 막는다.
