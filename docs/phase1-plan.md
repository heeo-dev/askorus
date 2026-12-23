# Phase 1 구현 계획

2026-10-26 작성. 기준은 Claude Docs의 'Phase 1 설계'(rev 46, 7절의 결정과 짝 맺기 다시 묻기를 반영한 것은 rev 51, A3 결정과 작업 방식은 rev 54, N5 목표는 rev 55, A4 서버 모드는 rev 56, 세션 파일은 rev 57)와 '제품 방향과 Phase 설계'다. 설계와 다르게 해야 할 일은 아래 '물어볼 것'에 적고, 정해지면 원본 설계 문서를 고친다.

**2026-11-14부터 짝 맺기는 QR 없이 한다(26절, #58): 폰이 내 계정에서 찾은 PC를 고르고, PC의 창이나 짝 맺은 폰이 허락한다.** **2026-11-13부터 폰과 PC의 연결은 내장 Tailscale 하나뿐이다(25절, #57).** 아래 5~24절은 그때그때의 기록이라, 거기 나오는 `tailscale serve`, `Tailscale-User-Login`·`X-Forwarded-For` 머리글, 127.0.0.1 포트, HTTPS 인증서, Funnel 감시, 시험 페이지(`-test-page`), `serveHosts`·`tailscaleOwner` 설정, 폰의 Tailscale 앱 안내는 지금 코드에 없다. 지금의 모습은 1~3절의 표와 25절이다.

## 1. 저장소 구조

```
Askorus/
├─ agent/                     PC 에이전트 (Go 모듈, 단일 실행 파일)
│  ├─ cmd/askorus-agent/    main: setup · start · shutdown · serve · status · login · logout · pair · devices · check · sessions · info · open · new · ask · stop · rm · hidden · folders · autostart · path · uninstall · version
│  ├─ internal/core/          Claude를 모르는 공통 타입: Session, State, Capability, Adapter 인터페이스
│  ├─ internal/config/        설정 파일(허용 폴더, 포트, 기본 모델·노력 수준, 폴더별 열어 두기)
│  ├─ internal/logx/          로그. 토큰·대화 내용 키는 지워서 남긴다
│  ├─ internal/devices/       기기 토큰 해시 저장소 (파일이 바뀌면 다시 읽어 서버와 CLI가 같이 씀)
│  ├─ internal/pairing/       짝 맺기 창·코드·PC 허용, 코드 없는 요청(`direct.go`, #58) (pair 명령과 서버가 파일로 주고받음)
│  ├─ internal/dialog/        PC 화면에 띄우는 허용 창 (#58)
│  ├─ internal/tsnode/        에이전트의 Tailscale 기기(tsnet): 로그인, 망 안에서 듣기, 보낸 쪽 확인(WhoIs) (#57)
│  ├─ internal/api/           HTTP 서버: 내장 기기에서만 열림, 보낸 쪽 확인, Host 검사, 토큰 확인, /v1 라우트
│  └─ internal/adapter/claude/  Claude 어댑터: claude 실행기, agents --json 파서, 대화 기록 수집기 (Claude 코드는 여기만)
├─ app/                       폰 앱 (React Native + Expo, TypeScript)
│  ├─ src/i18n/               ko.json · en.json
│  ├─ src/connections/        연결 목록 (kind: pc, 뒤에 handoff · direct · cloud-pc)
│  ├─ src/tailnet/            앱의 Tailscale 기기: 로그인, 요청 보내기 (#57)
│  ├─ modules/tailnet/        그 네이티브 모듈 (Kotlin, tsbridge를 부름)
│  └─ src/api/                에이전트 /v1 클라이언트 (모르는 필드는 무시)
├─ tsbridge/                  앱의 Tailscale 부분 (Go, tsnet. gomobile로 Android 앱에 넣는다, #57)
└─ docs/                      이 계획, 뒤에 설치 문서·API 문서. 공개할 때 설계도 여기로 옮긴다
```

## 2. 단계와 관문

설계의 '단계별 계획' 순서를 따른다: Windows 에이전트 → Android → iOS.

| 단계 | 할 일 | 관문 |
| --- | --- | --- |
| A1 | Go 모듈, 설정, 로그, HTTP 서버(`/v1/info`, `/v1/stream`=404), 세션 수집기(읽기만), `GET /v1/sessions` | 단위 테스트 통과. 실제 PC에서 `askorus-agent sessions`가 1초 안에 목록을 낸다 **(완료)** |
| A2 | 기기 토큰과 짝 맺기: `askorus-agent pair`(5분 창, QR, 128비트 코드), `POST /v1/pair`, PC 화면 허용 확인, `devices`·`revoke`, 실패 횟수 제한, `Tailscale-User-Login` 검사 (지금: 보낸 쪽은 내장 기기가 망에 직접 물어 정한다, 25절. 짝 맺기는 PC 고르기와 허락 셋이고 QR은 예비, 26절) | 폰 브라우저나 curl로 짝 맺고 토큰으로 `/v1/info` 접근 **(PC 안 시험까지 완료. 폰에서 하는 시험은 serve 설정 뒤)** |
| A3 | 실행기: 열기(실행 규칙 5가지), 새 세션, 멈추기, 지우기. 원격 링크 20초 대기, `Workspace not trusted` 잡기. 열기·새 세션은 작업 id 방식 | 가짜 claude 테스트 통과, 실제 PC에서 F3–F6 수동 시험 **(완료, 8절)** |
| A4 | 서버 관리자(F10): 폴더별 `claude remote-control`, Ctrl+C 종료, 재시작 시 다시 띄우기, 서버 세션에 '서버' 배지 | 실제 PC에서 Claude 앱으로 그 폴더에 새 세션 생성 **(PC 쪽 시험 완료, 폰에서 새 세션 만들기는 사용자 확인 대기, 10절)** |
| A5 | 설치 점검(`check`), serve 포트 고르기 안내(#57로 없앰. 지금은 `login`과 setup의 Tailscale 로그인 단계), 자동 시작(일반 권한), `uninstall`, 관리자 권한 서비스 감지(A3에서 옮김, 2026-10-26) | **에이전트 관문:** 명령줄 요청만으로 F1–F6, F10 동작 + 확장 원칙 11개 **(만듦. 자동 시작 등록은 사용자 확인 대기, 11절)** |
| B1 | Expo 앱: 짝 맺기(QR. 지금은 26절: 앱에서 PC 고르기, QR은 예비. 시험 페이지는 #57로 지움), 세션 목록·검색·필터, 상세 시트, 새 세션, 폴더 화면, 설정, 오류 화면, ko/en (13절) | 실제 폰에서 시험 페이지로 되던 것이 앱으로 모두 됨 |
| B2 | Android 내부 테스트 트랙(15절, 절차는 `docs/android-release.md`) | **본인 폰에서 1주일 실제 사용** **(B2-1 완료, B2-2는 MT-05·08만 남음. 나머지는 미룸, 18절)** |
| C | iOS(EAS 빌드, TestFlight), 데모 모드 | TestFlight 외부 테스터 심사 통과 **(미룸, 18절)** |
| D | macOS·Linux 에이전트(구현 전 테스트 5 포함), 서명·공증, 공개 | — **(미룸, 18절. macOS·Linux 에이전트는 2026-11-11에 앞당김, 21절, #52)** |
| E | 2차: 최근 대화 미리보기(F8), 우리 쪽 알림(F9), Tailscale 내장(`tsnet`) | F8 끝남(19절), F9 미룸(20절), Tailscale 내장은 에이전트와 앱 모두에 넣고 그것만 남김(25절, #57, 2026-11-13) |
| P2 | Phase 2 한 번에 묻기(제품 방향 문서) | E 다음 |

## 3. 요구사항 → 코드

| ID | 내용 | 지키는 곳 |
| --- | --- | --- |
| F1 | 세션 목록(제목·폴더·시각·상태) | `adapter/claude/transcripts.go`(기록 파일), `agents.go`(실행 상태), `adapter.go`(합치기·상태 판정·캐시), `api` `GET /v1/sessions` |
| F2 | 검색·필터 | `core.Filter`(q·folder·state), 앱 목록 화면 |
| F3 | 원격으로 열기 | `adapter/claude/runner.go` 실행 규칙(A3), `api` `POST /v1/sessions/{id}/open`, 앱 `Linking.openURL` |
| F4 | 새 세션 | `runner.go` 새 세션 인자(A3), `config.Folders` 허용 목록, 앱 새 세션 화면 |
| F5 | 멈추기·지우기 | `runner.go` `stop`·`rm`(A3), 앱 지우기 재확인 |
| F6 | PC에서 이어 보기 안내 | `core.Session.AttachCommand`(어댑터가 채움), 앱 복사 버튼 |
| F7 | 여러 PC | 앱 `connections`(연결 목록, 원칙 8) |
| F10 | 폴더 열어 두기 | `config.Folder.Server`, `adapter/claude/server.go`(A4), `api` `GET /v1/folders`·`PUT /v1/folders/{id}/server` |
| N1 | 중계 서버 없음 | 우리 서버는 없다. 에이전트와 앱이 스스로 밖으로 보내는 것은 내장 Tailscale의 통신뿐이다(로그인, 기기 찾기, 직접 연결이 안 될 때 암호화된 채로 지나가는 Tailscale 중계. 진단 로그는 끔. 앱은 사용자가 로그인을 누르기 전에는 이것도 하지 않는다, 25절). 그 밖의 예외는 사용자가 켠 연동(알림 푸시, 판정 모델)과, 폰이 물을 때 하는 에이전트 업데이트 확인과 받기(27절, 0.5.0부터 기본 켬, `askorus-agent update off`로 끔)뿐이고 무엇이 어디로 가는지 앱 설정과 `check`에 보인다(2026-10-29 다듬음, 설계 rev 67). AI CLI가 스스로 하는 통신은 규칙 밖. 앱은 연결 목록의 주소로만 접속 |
| N2 | 정해진 동작만 | `runner.go`: 명령 종류(enum)별로 인자를 만들고 금지 플래그 검사. 셸 없이 `exec.Command(exe, args...)`. `.cmd`/`.bat`은 실행 거부 |
| N3 | 일반 권한 | `serve`는 관리자 권한이면 시작을 거부, 자동 시작은 HKCU Run(일반 권한), 관리자 서비스 감지(`adapter/claude/daemon.go`) |
| N4 | 짝 맺은 기기만 | 둘 다 맞아야 한다: ① 에이전트의 Tailscale 기기가 본, 주인 계정의 기기에서 온 요청(`api/caller.go`, `cmd/askorus-agent/node.go`의 `viaNode`) ② 짝 맺은 기기의 토큰(`devices` 해시 저장소, `api` 토큰 미들웨어와 실패 횟수 제한). `pairing`(PC 고르기와 두 자리 숫자, 허락 셋: 짝 맺기 창·PC 화면의 창(`internal/dialog`)·짝 맺은 폰. QR 코드는 예비, 26절), `devices revoke`. 앱은 자기 계정의 기기에만 보낸다(`tsbridge.Fetch`) |
| N5 | 빠름 | 수집기 캐시: 파일별 크기·수정 시각, 덧붙은 부분만 읽기 |
| N6 | 플랫폼 | Go 크로스 빌드, 경로는 `os.UserHomeDir`·`os.UserConfigDir` |
| N7 | 설치 쉬움 | 단일 실행 파일, 앱에서 PC를 눌러 짝 맺기(QR은 예비, 26절). Tailscale은 설치하지 않고 양쪽에서 한 번씩 로그인만 한다(25절) |
| N8 | 비밀값 보호 | 토큰은 SHA-256 해시만 저장, `logx`가 token·authorization·prompt·content 키를 지움, 앱은 `expo-secure-store` |
| N9 | 다국어 | 앱 `src/i18n/ko.json`·`en.json`. 에이전트 API는 코드(`code`)만 돌려주고 문장은 앱이 고른다 |
| N10 | 로그인 정보 비접촉 | 수집기는 `~/.claude/projects`, `~/.claude/sessions/<pid>.json`(이름이 숫자.json인 파일만, 2026-10-26 사용자 허락), `daemon.lock`·`daemon.status.json`만 읽는다. `.credentials.json`·`~/.claude.json`·`sessions/*.key`는 열지 않는다(테스트로 확인) |

| # | 확장 원칙 | 지키는 곳 |
| --- | --- | --- |
| 1 | `claude:<uuid>`와 `agent` 필드 | `core.SessionID`(형식 검사), 모든 세션 응답에 `agent` |
| 2 | Claude 코드는 어댑터 하나에만 | `internal/adapter/claude`만 Claude를 안다. `core`·`api`·`config`·`devices`는 `core.Adapter` 인터페이스만 쓴다 |
| 3 | capability 목록 | `core.Capability`, `/v1/info`의 `capabilities`(어댑터별)와 `reserved`(ask·tui·chat) |
| 4 | `/v1`은 필드를 더하기만 | API 타입에 필드 삭제 금지 규칙(주석), 앱 파서는 모르는 필드 무시 |
| 5 | `/v1/stream` 자리 | `api`가 404 + `code: not_implemented` |
| 6 | 열기 방식 자리 | 세션 응답 `openModes: ["official"]`, 앱 상세 시트의 열기 방식 영역 |
| 7 | 권한 해제 옵션 금지 | `runner.go`의 금지 플래그 검사(모든 실행에 적용) + 테스트 |
| 8 | 연결 종류 | 앱 `connections` 저장 구조의 `kind` |
| 9 | 두 입구 | 앱 탭 구조에 '한 번에 묻기' 탭 자리(숨김) |
| 10 | 다국어 | N9와 같음 |
| 11 | 로그인 정보 비접촉 | N10과 같음 |

## 4. 테스트 방법

2026-10-27부터 테스트 기준은 `docs/testing.md`다(단계, 회귀 규칙, 시나리오 목록, 회귀 표). 아래는 처음 계획이다.

- **단위 테스트** (`go test ./...`): 설정 검증, 로그 가리기, Host 검사, 토큰 확인, 대화 기록 파서(`testdata/`의 가짜 기록), `agents --json` 파서, 상태 판정, 필터. 실제 대화 기록은 저장소에 넣지 않는다.
- **가짜 `claude` 실행기 테스트**: 테스트 실행 파일이 `ASKORUS_FAKE_CLAUDE=1`이면 가짜 `claude`로 동작한다(`internal/adapter/claude/fake_test.go`). 가짜는 받은 인자를 파일에 적고 정해 둔 출력·종료 코드를 낸다. 인자 배열, 금지 플래그 거부(거부되면 프로세스를 아예 띄우지 않음), 시간 초과, 종료 코드를 보고, A3에서 `Workspace not trusted` 처리를 더한다.
- **실제 PC 수동 시험**: 일반 권한 셸에서. A1은 읽기 명령(`claude agents --json --all`, `claude --version`)만. A3부터 실제 열기·새 세션은 사용자 확인 뒤 시험 폴더에서. Tailscale 로그인은 사용자가 직접 한다(25절. 처음 계획의 'serve 설정'은 없어졌다).

## 5. A1 결과 (2026-10-26)

확인한 형식(메타데이터만 봄): `agents --json --all`은 배열이고 항목에 `pid`·`id`·`cwd`·`kind`·`startedAt`(ms)·`sessionId`·`name`·`status`·`state`가 있다. 기록 폴더에는 `<uuid>.orphaned-<시각>-<해시>.jsonl` 파일과 빈 `.jsonl`이 있어 뺀다. `claude`는 `~\.local\bin\claude.exe`(네이티브 실행 파일)다. 가장 큰 기록 파일은 약 38MB, 전체 약 217MB다.

만든 것:

- `agent/` Go 모듈(`go 1.27.3`, 표준 라이브러리만).
- `askorus-agent serve`: 127.0.0.1에만 열고 Host 검사(127.0.0.1·localhost·::1·설정의 `serveHosts`), `Origin` 헤더·OPTIONS 거부(CORS 없음), 기기 토큰 확인, `Tailscale-User-Login`이 `tailscaleOwner`와 다르면 거부, `GET /v1/info`, `GET /v1/sessions?q=&folder=&state=&agent=`, `/v1/stream`은 404 `not_implemented`. 로그에는 시각·경로(쿼리 제외)·기기 id·상태 코드·걸린 시간만.
- `askorus-agent sessions [-state] [-q] [-folder] [-json]`, `info`, `devices list|add|revoke`(짝 맺기 전 임시 도구. A2에서 QR 짝 맺기로 바꾼다).
- 수집기: `custom-title` → `<uuid>/custom-title.json` → `agent-name` → `ai-title` 순 제목, 사이드체인 줄 제외, 마지막 `cwd`·`timestamp`·모델, 마지막 `bridge_status` 링크(`https://claude.ai/code/session_…`만 받음), 마지막 질문 앞 80자, 덧붙은 부분만 읽는 캐시.
- 상태: `background`+살아 있는 pid → running, `background` 그 밖 → stopped, 그 밖의 kind+pid → terminal, 기록만 → history. `agents`를 못 읽으면 전부 unknown(잘못 '기록만'으로 보고 이미 열린 세션을 재개하지 않게).
- 실행기: 셸 없이 인자 배열, 허용 목록(지금은 `--version`, `agents --json --all`만) + 권한 플래그 거부 목록, `.cmd`·`.bat` 등 스크립트 거부, 15초 시간 제한, Windows에서 콘솔 창 숨김.

시험 결과:

- `go vet ./...`, `go test ./...` 모두 통과(7개 패키지).
- 실제 PC(읽기 명령만): 세션 70개(running 1, terminal 1, history 68), 원격 링크 있는 것 34개, desktop 배지 16개.
- 속도: `claude agents --json --all` 하나가 1.3~1.5초 걸린다. 그래서 기록 읽기와 동시에 돌리고, 결과는 2초 동안 그대로 쓰고 1분까지는 먼저 돌려준 뒤 뒤에서 새로 받는다. `serve` 시작 때 캐시를 채운다. 첫 실행(캐시 없음)은 약 2초, 그 뒤 `GET /v1/sessions`는 20ms 안팎(20번 잰 값 19–72ms). N5(1초) 충족은 서버가 켜져 있는 동안 기준이다.
- 임시 설정 폴더와 임시 토큰으로 `serve`를 띄워 확인: 토큰 없으면 401, `/v1/stream` 404, 로그에 토큰·검색어 없음. 시험 뒤 서버를 끄고 토큰 파일을 지웠다.

남은 것(A1 범위 밖으로 미룸): 관리자 권한 실행 경고(A5), `app/` Expo 뼈대.

## 6. A2 결과 (2026-10-26)

만든 것:

- `askorus-agent pair`: 서버가 켜져 있는지 보고, `tailscale serve status`에서 에이전트 포트를 가리키는 HTTPS 주소를 찾아 5분짜리 짝 맺기 창을 연다. 터미널에 QR(어두운 배경 기준, `-light-terminal`로 바꿈)과 손으로 넣을 코드, 같은 QR의 PNG 경로를 보여 준다. serve가 아직 없으면 설정 명령을 안내만 하고 직접 바꾸지 않는다. `-host`·`-port`로 직접 줄 수도 있다. 기다리는 동안 `c`를 치고 Enter를 누르면 링크를 클립보드에 복사한다(R-95, 11-11: 옛 PowerShell 창에서는 빠른 편집을 끈 동안 마우스로 선택할 수 없다).
- QR 내용: `askorus://pair?v=1&host=<MagicDNS 이름>&port=<serve HTTPS 포트>&code=<코드>`. 코드는 128비트 난수를 base32로 쓴 26자(A–Z, 2–7). 앱의 딥 링크로도 쓴다. 앱은 host가 `ts.net` 아래 이름일 때만 받는다(R-94, 11-10: 남이 보낸 링크가 다른 서버를 가리키면 그 서버가 스스로 허용하고 질문을 받게 된다). 확인 화면에 '내 PC 화면에 나온 주소와 같을 때만, 남이 보낸 링크나 QR이면 짝 맺지 마세요'를 보이고, 이미 다른 PC가 있으면 새 PC를 현재 PC로 바꾸지 않고 PC 고르기를 연다(목록에 주소도 보임). PC가 보낸 원격 링크는 앱이 `https://claude.ai/code/session_…` 꼴일 때만 연다. 코드를 보내기 전에 앱이 그 PC가 내 tailnet 안의 기기인지 폰의 네트워크에 묻는다(#42, R-96, 11-11): 이름이 풀리는 주소가 모두 Tailscale 대역(`100.64.0.0/10`, `fd7a:115c:a1e0::/48`)이고 그 주소로 가는 길이 VPN 인터페이스와 Tailscale 주소로 나갈 때만 보낸다. Funnel로 인터넷에 낸 이름(공인 주소), 다른 tailnet의 이름(주소 없음), Tailscale 없이 닿는 100.x 주소는 거절하고 코드를 보내지 않는다. 앱의 네이티브 모듈(`app/modules/tailnet-check`, Android)이 답하고, 모듈이 없는 빌드에서는 건너뛴다. 짝 맺을 때만 본다(짝 맺은 뒤의 이름은 내 tailnet의 기기만 가질 수 있다). 내 tailnet에 공유로 들어온 남의 기기는 걸러지지 않는다.
- `POST /v1/pair {code, deviceName}`(토큰 없이 받는 유일한 경로): `Tailscale-User-Login` 헤더가 있고 `X-Forwarded-For` 마지막 값이 Tailscale 주소(100.64.0.0/10, fd7a:115c:a1e0::/48)여야 하고, 로그인이 PC 주인 계정과 같아야 한다. 맞으면 바로 202와 요청 id를 돌려주고, PC의 `pair` 창에 "허용할까요? [y/N]"를 띄운다(PC 답은 최대 2분). 폰은 `POST /v1/pair/status {requestId}`를 1초마다 보내 결과를 묻는다. 허용되면 첫 응답에 256비트 토큰을 한 번만 담아 준다. 요청 id는 로그에 남지 않게 본문으로 보낸다. 허용 뒤 5분 안에 토큰을 가져가지 않으면 그 기기를 다시 지운다.
- 처음에는 폰이 요청 하나를 열어 둔 채 PC 답을 기다렸다. 실제 폰 시험(2026-10-26)에서 브라우저를 벗어나자 그 요청이 18초 만에 끊겨(408) 지금 방식으로 바꿨다. 시험 페이지는 요청 id를 탭에 저장해 새로 고쳐도 이어서 묻는다.
- 한 번만 쓰는 코드: 맞는 코드가 처음 들어오면 허용·거절·시간 초과와 상관없이 창이 닫힌다. 틀린 코드 5번이면 창이 닫힌다. 다른 기기가 짝 맺는 중이면 409.
- PC 주인 계정: 설정의 `tailscaleOwner`가 없으면 `serve` 시작 때 `tailscale status --json`에서 읽는다. 모르면 짝 맺기는 503 `owner_unknown`. MagicDNS 이름은 Host 허용 목록에 자동으로 더한다.
- Funnel: `serve` 시작 때 에이전트 포트에 Funnel이 켜져 있으면 시작을 거부한다(설계 '보안').
- 실패 횟수 제한: 주소마다 10분에 10번 틀리면 10분 동안 429. 모든 주소를 합쳐 10분에 100번이면 전부 10분 동안 429(주소를 바꿔 가며 시도하는 로컬 프로그램 대비). 토큰과 짝 맺기 코드 모두 센다.
- 기기 저장소는 파일이 바뀌면 다시 읽는다. 서버가 켜진 채 다른 창에서 `devices revoke`를 하면 그 토큰은 바로 401이 된다. 파일을 못 읽으면 어떤 토큰도 받지 않는다.
- `devices add`(A1의 임시 도구)는 없앴다. 기기는 `pair`로만 더한다.

시험 결과:

- `go vet ./...`, `go test ./...` 모두 통과(9개 패키지). 짝 맺기 허용·거절·시간 초과·틀린 코드 잠금·만료·동시 요청·이름 검사, 헤더·주소·계정 검사, 실패 횟수 제한, 다른 프로세스의 revoke 반영을 테스트한다.
- 실제 PC(임시 설정 폴더, serve 설정은 그대로): `serve` 시작 때 Tailscale 상태를 읽었고 "serve가 아직 에이전트를 가리키지 않음"을 알렸다. `pair`로 QR을 띄우고 serve가 붙이는 헤더를 흉내 낸 로컬 요청으로 짝 맺기를 끝까지 했다. 다른 계정 403, 틀린 코드 403, LAN 주소 403, 맞는 코드 + PC에서 y → 200과 토큰, 그 토큰으로 `/v1/sessions` 200, 같은 코드 다시 쓰기 404, 서버가 켜진 채 `devices revoke` → 바로 401. `devices.json`과 로그에 토큰이 없고, 끝나면 짝 맺기 파일이 남지 않았다. 시험 뒤 서버를 끄고 임시 폴더를 지웠다.
- 새 방식(시작 뒤 다시 묻기)도 PC 안에서 끝까지 시험했다: 시작 202(154ms), 5초 자리를 비운 뒤 다시 물어 approved와 토큰, 같은 id로 다시 물으면 404, 그 토큰으로 `/v1/info` 200, 로그에 요청 id·토큰 없음.
- 처음 시험에서 PowerShell 파이프로 넣은 "y"가 거절로 읽혔다. 답 앞의 BOM을 지우고, y가 아닌 답은 무엇을 받았는지 보여 주게 고친 뒤 다시 시험해 통과했다.

실제 폰 시험(2026-10-26, S23, serve 8790): 시험 페이지로 짝 맺기와 세션 목록이 됐다. 알게 된 것 두 가지를 B1에 넘긴다.

- 삼성 인터넷은 `https://claude.ai/code/session_…` 링크를 Claude 앱으로 넘기지 않고 새 탭에서 연다(주소창 옆 앱 아이콘을 눌러야 앱으로 감). 시험 페이지는 Android에서 `intent://…#Intent;scheme=https;package=com.anthropic.claude;S.browser_fallback_url=…;end`로 앱을 지정해 연다(삼성 인터넷에서 바로 앱으로 열리는 것을 확인). 앱에서도 Android는 패키지를 지정해 열고, 앱이 없으면 https로 연다.
- 앱으로 넘어갔다 돌아오면 브라우저가 새 탭으로 열 수 있다. 시험 페이지는 토큰을 탭이 아니라 브라우저(localStorage)에 둔다. 앱은 보안 저장소에 두므로 상관없다.

남은 것: 앱(B1)에서 실제 폰으로 다시 하는 시험, PC 트레이 메뉴의 허용 창(A5), 시작 뒤 Funnel이 켜지는 경우의 주기 점검(A5).

## 7. 정한 것 (2026-10-26, 사용자가 '제안대로'로 정함)

1. Go 모듈 경로는 `github.com/heeo-dev/askorus/agent`. GitHub 조직 이름이 바뀌면 같이 바꾼다.
2. 실행 파일 이름은 `askorus-agent`. 설계 문서의 `agent pair`·`agent devices`·`agent revoke`는 `askorus-agent pair`·`askorus-agent devices`·`askorus-agent devices revoke`다.
3. 설정 위치는 `os.UserConfigDir()/Askorus`(Windows `%AppData%\Askorus`). `agent.json`(설정), `devices.json`(토큰 해시), `logs\agent.log`. `ASKORUS_AGENT_DIR`로 바꿀 수 있다.
4. 제목 순서는 `custom-title` → `<uuid>/custom-title.json` → `agent-name` → `ai-title`.
5. 데스크톱 앱 세션(`entrypoint: claude-desktop`)도 목록에 넣고 `desktop` 배지를 단다.
6. 목록의 `agents` 결과는 2초 동안 그대로, 1분까지는 먼저 돌려주고 뒤에서 새로 받는다. 에이전트가 상태를 바꾸면 바로 지운다.
7. `agents`를 못 읽으면 상태는 `unknown`이고, 이어 보기 명령을 주지 않는다.
8. 위 2–7과 A2의 짝 맺기 세부는 원본 'Phase 1 설계'에도 적었다.

이전에 물었던 것(모두 정해짐, 2026-10-26): serve는 HTTPS 8790으로 설정했다. 멈춘 bg 세션은 `pid`·`status`가 빠지고 `state: stopped`만 남는 것을 확인했다. 폰 시험은 시험용 웹 페이지(`serve -test-page`)로 한다. PC 터미널 문구는 영어와 한국어를 함께 낸다.

## 8. A3 결과 (2026-10-26)

정한 것(사용자):

- **지우기(F5)**: `claude rm`으로 bg 목록에서 빼고, 에이전트의 숨김 목록(`hidden.json`)에 적어 우리 목록에서도 뺀다. 대화 기록 파일은 지우지 않는다. `askorus-agent hidden unhide <id>`로 되돌린다.
- **모델·노력 수준**: 요청이나 설정(`defaultModel`·`defaultEffort`)에 값이 없으면 `--model`·`--effort`를 붙이지 않고 Claude Code 기본값을 쓴다.

만든 것:

- 실행기 허용 목록: `--bg`, `--resume <id>`, `--remote-control [이름]`, `-n <이름>`, `--model`, `--effort`, `stop <id>`, `rm <id>`, `logs <id>`만. 값은 `-`로 시작할 수 없다. 권한 플래그 거부 목록은 그대로 먼저 본다.
- 실행 규칙 5가지(설계 '실행 규칙')와 원격 링크 20초 대기. 재개는 세션의 원래 폴더에서 실행한다(claude가 폴더 기준으로 세션을 찾음). 멈춘 bg 세션은 플래그 없이 재개한다. 멈춘 뒤에는 프로세스가 사라질 때까지 기다린다. 세션마다 한 번에 동작 하나만.
- 'Workspace not trusted'를 잡아 `workspace_not_trusted`(412)로 알린다.
- API: `POST /v1/sessions/{id}/open`, `POST /v1/sessions {folder, name, model, effort}`, `POST /v1/sessions/{id}/stop`, `DELETE /v1/sessions/{id}`, `GET /v1/folders`. 오류 코드와 상태: 없음 404, 진행 중 409, 터미널 아닌 세션 멈추기 409, 상태 모름 503, 신뢰 안 됨 412, 링크 시간 초과 504, 실행 실패 502. 지우려는 세션의 워크트리에 커밋하지 않은 변경이 있어 `claude rm`이 남기면 `session_worktree_dirty` 409(#77, 다시 시도하지 않음).
- capability: claude를 찾으면 `list`·`start`·`resume`·`stop`·`remove`·`open_official`.
- 명령줄: `folders [list|add|remove]`, `open`, `new`, `stop`, `rm`, `hidden`. `folders add`는 실행 중인 서버에도 바로 반영된다.
- 시험 페이지: 세션마다 열기·멈추기·지우기(두 번 확인) 버튼, 새 세션 폼.
- 모델 이름 검사가 `-`로 시작하는 값을 받던 것을 고쳤다(실행기에서도 막혔지만 API에서 먼저 막는다).

시험 결과:

- `go vet ./...`, `go test ./...` 통과(10개 패키지). 가짜 claude가 bg 상태를 기억하고(`--bg`, `stop`, `rm`) 원격 링크 줄을 써서, 상태별 인자·작업 폴더·링크 대기·신뢰 오류·시간 초과·동시 동작·숨김을 본다.
- 실제 PC(시험 폴더 `.local\rc-test`):

| 경우 | 결과 | 걸린 시간 |
| --- | --- | --- |
| 새 세션 | `--bg --remote-control asksemble-a3-test -n …`, 원격 링크 받음 | 13.0초 |
| 실행 중 세션 열기 | 아무것도 실행 안 함, 링크만 | 11.7초 |
| 멈추기 | `claude stop`, 멈춤 확인 | 8.4초 |
| 멈춘 세션 열기 | `--bg --resume <id>`(플래그 없음), 같은 id·같은 링크, 복사본 없음 | 17.6초 |
| 기록만 세션 열기 | `--bg --resume <id> --remote-control -n <제목>`, 새 링크 | 18.5초 |
| 터미널 세션 열기 | 아무것도 실행 안 함, `/rc` 안내, agents 수 그대로 | — |
| 신뢰 안 한 폴더에 새 세션 | 신뢰 필요 오류, 세션 안 생김 | 2.2초 |
| 지우기 | 멈춘 뒤 `claude rm`, 숨김 목록에 들어감, 기록 파일 남음 | — |

- 폰 시험에서 찾은 것 두 가지(2026-10-26):
  - 질문에 답을 마친 bg 세션은 pid가 있는 채로 `state: done`이 된다. 처음에는 `done`을 '멈춤'으로 읽어서, 멈추기가 아무것도 하지 않았고 이어진 열기가 살아 있는 세션을 `--resume`해 **복사본**을 만들었다. 이제 pid가 있으면 상태 값과 상관없이 실행 중으로 본다. 멈추기는 pid가 사라질 때까지 기다리고, 재개 직전에 pid가 남아 있으면 재개하지 않는다.
  - 한 번도 질문하지 않은 새 세션은 멈추는 순간 `claude agents`에서 사라진다. 그래서 이어진 `claude rm`이 실패해 숨김까지 가지 못했다. 이미 사라졌으면 `rm`을 건너뛰고 숨긴다.
- 처음 새 세션 결과가 '멈춤'으로 보였다. 링크를 받은 직후 예전 목록을 다시 써서였고, 결과를 만들 때 목록을 새로 받게 고쳤다.

남은 것(A3):

- **속도** → 줄임(2026-10-26): 결과를 만들 때 `claude agents`를 다시 부르지 않고, 새 세션 id는 `claude agents` 대신 기록 파일 이름(짧은 id로 시작)으로 찾는다. 열기 한 번에 `claude agents`는 상태 확인 1번만, 새 세션은 0번(테스트로 고정). 서버 경로(API + 작업)로 잰 값:

| 동작 | 전 | 지금 | Claude 자체 시간 |
| --- | --- | --- | --- |
| 실행 중 세션 열기 | 11.7초(명령줄) | 1.5초 | — |
| 멈춘 세션 열기 | 14.9초 | 14.2초 | 약 12초 |
| 새 세션 | 13~19초 | 12.7초 | 약 12.2초(명령 2.1초 + 원격 연결 약 10초) |

  남은 시간은 Claude가 원격 연결을 붙이는 시간이다. `~/.claude/sessions/<pid>.json`의 `bridgeSessionId`도 기록 파일의 링크 줄보다 0.3초 빠를 뿐이라 쓰지 않는다. 명령줄 명령은 매번 기록 파일을 처음부터 읽어(3~4초) 서버보다 느리다.
- **관리자 권한 서비스 감지**: A5(설치 점검)로 옮겼다(2026-10-26 사용자 결정).
- ~~**폰에서 열기**~~ → 고침(2026-10-26): 폰 시험에서 열기가 PC에서는 성공(14.9초)했는데 폰은 응답 전에 끊겨 "Failed to fetch"가 떴다. 열기와 새 세션은 이제 바로 202와 작업 id를 돌려주고, 폰이 `GET /v1/jobs/{jobId}`로 1초마다 묻는다(`running` → `done`이면 열기 결과, `failed`면 오류 코드). 작업은 시작한 기기만 볼 수 있고, 같은 동작을 다시 보내면 진행 중인 작업에 붙는다. 끝난 작업은 10분 동안 읽을 수 있고, 에이전트가 다시 켜지면 사라진다. 멈추기·지우기는 다시 보내도 안전해서 지금은 그대로 둔다.

## 9. 물어볼 것

지금 물어볼 것은 없다. N5는 "실행 중 세션 열기 2초 안, 깨우기·새 세션은 보통 15초 안(앱은 '켜는 중'을 보여 주며 기다림)"으로 고쳤다(2026-10-26 사용자 결정, 설계 rev 55).

## 10. A4 결과 (2026-10-26)

먼저 확인한 것(Windows 10, Claude Code 2.1.310, 시험 폴더 `.local\rc-test`):

| 끄는 방법 | 결과 |
| --- | --- |
| 숨긴 새 콘솔 + Ctrl+C 신호(`GenerateConsoleCtrlEvent`) | 무시됨. 15초 뒤에도 실행 중 |
| Ctrl+Break 신호 | 0.0초 만에 강제 종료(정리 없음) |
| **가상 터미널(ConPTY)에 Ctrl+C 키(0x03)** | **1.5초 만에 정상 종료, 'Environment preserved'** |

서버 화면은 Ctrl+C를 신호가 아니라 키로 읽는다. 그래서 서버는 가상 터미널 안에서 띄우고, 끌 때 Ctrl+C 키를 보낸다(`golang.org/x/sys/windows`를 새로 씀).

만든 것:

- **서버 관리자**(`adapter/claude/server.go`, `pty_windows.go`): `claude remote-control --name <폴더 이름> --spawn same-dir|worktree --capacity N`을 가상 터미널에서 띄운다. 화면에서 'Connected', 환경 id, `Capacity n/m`만 읽고 나머지는 버린다. 끄면 Ctrl+C 키, 8초 안에 안 끝나면 강제 종료. 스스로 끝나면 2초·10초·30초·1분·5분 간격으로 다시 띄운다.
- **신뢰하지 않은 폴더**: 터미널에서는 서버가 `Trust <폴더>? [y/N]`를 묻고 기다린다(`--bg`처럼 바로 끝나지 않음). 에이전트는 절대 y로 답하지 않고 Ctrl+C로 거절하고 `untrusted`로 알린다. 1분마다 다시 확인한다(그사이 PC에서 신뢰했을 수 있음).
- **다른 서버가 있는 폴더**: `bridge-pointer.json`의 pid가 살아 있고 우리 서버가 아니면 `external`로 두고 건드리지 않는다.
- **설정에 맞추기**: `agent.json`의 폴더별 `server.enabled`가 원하는 상태다. `serve`가 5초마다, 그리고 설정이 바뀌면 바로 서버를 켜고 끈다. 에이전트가 끝날 때 모든 서버에 Ctrl+C를 보낸다. 에이전트가 강제로 죽으면 가상 터미널이 닫히면서 서버도 함께 끝난다(고아 없음).
- **API**: `PUT /v1/folders/{id}/server {enabled, spawn, capacity}`, `GET /v1/folders`에 실제 상태(`status`: off·starting·running·failed·untrusted·external, 세션 수, 환경 id)와 `isGit`. `worktree`는 git 저장소만.
- **명령줄**: `askorus-agent folders serve ID on|off [-spawn] [-capacity]`.
- **서버 세션 표시**: 서버가 만든 세션은 서버 프로세스의 자식이다(실제로 `claude --print --sdk-url …`가 서버 아래에서 돈다). `claude agents`에는 `interactive`로 보이지만, 목록에서는 '실행 중' + `server` 배지로 보이고, 열기를 누르면 `/rc` 안내 대신 링크(없으면 `server_session` 안내)를 준다.
- **capability**: Windows에서 `serve`를 알린다.
- **시험 페이지**: '4. 폴더 열어 두기'에서 켜기·끄기와 상태.
- 로그: 서버 상태가 바뀔 때마다 한 줄(폴더·상태·다시 띄운 횟수·오류).

시험 결과:

- `go vet ./...`, `go test ./...` 통과(11개 패키지). 가짜 claude가 진짜 서버처럼 가상 터미널에서 화면을 그리고, Ctrl+C 키로만 끝나고, 신뢰 질문을 낸다. 시작·정상 종료·같은 옵션 무시·옵션 바뀌면 다시 띄우기·신뢰 안 됨(y를 누르지 않음, 1분 뒤 다시)·스스로 끝나면 다시 띄우기·다른 서버 존중·Ctrl+C 무시 시 강제 종료·서버 세션 표시를 본다.
- 실제 PC(임시 설정 폴더로 띄운 두 번째 에이전트, 포트 8791):

| 시험 | 결과 |
| --- | --- |
| `rc-test` 열어 두기 켬 | 서버가 에이전트 자식으로 뜸, `bridge-pointer.json`에 그 pid, 미리 만든 세션이 서버의 자식으로 돎 |
| 명령줄로 끔 | 4.6초 뒤 서버와 세션 프로세스 모두 끝남(설정 확인 주기 5초 포함) |
| 다시 켬 | 1.1초 만에 서버가 다시 뜸 |
| 에이전트를 강제로 죽임 | 서버도 바로 끝남, 남은 프로세스 없음 |
| 신뢰하지 않은 폴더 | 1초 안에 `untrusted`, 서버 프로세스 안 남음, 15초 동안 다시 띄우지 않음 |

- **폰에서 확인(A4 관문 통과, 2026-10-26 23:05)**: 시험 페이지에서 `rc-test`를 켜자 5초 만에 '열려 있음', Claude 앱의 PC 목록에서 이 폴더를 골라 만든 세션이 서버의 자식으로 떴고, 시험 페이지에 `[폴더 서버]` 배지로 보였다.

세션 파일 읽기(2026-10-26, 사용자 허락):

- `~/.claude/sessions/<pid>.json`은 살아 있는 세션 프로세스마다 하나씩 있고, 원격이 켜져 있으면 원격 세션 id(`bridgeSessionId`)가 적힌다. `--rc` 없이 연 터미널 세션에는 없다. 이름이 `<숫자>.json`인 파일만 읽고, 옆의 `<pid>.<해시>.key` 파일은 열지 않는다(테스트로 고정).
- `--rc`(또는 `/rc`)로 연 터미널 세션: 목록에 링크와 `rc` 배지('원격 켜짐')가 붙고, 열기를 누르면 `/rc` 안내 대신 링크를 준다.
- **`claude agents`가 빠뜨리는 세션**: 실제 PC에서 터미널에 열려 있던 세션 둘(그중 하나는 관리자 권한 터미널)이 `claude agents --json --all`에 없었다. 그래서 '기록만'으로 보였고, 열면 다른 프로세스가 쓰는 세션을 `--resume`할 뻔했다. 세션 파일에 살아 있는 프로세스가 있으면 터미널(또는 bg) 세션으로 보게 고쳤다.
- 새 세션·재개 때 원격 링크도 이 파일에 생기면 바로 쓴다.

남은 것:
- 앱(B1)의 폴더 화면은 이 API를 그대로 쓴다.
- macOS·Linux 서버는 D 단계(지금은 Windows만 `serve`를 알림).

## 11. A5 결과 (2026-10-27)

만든 것:

- **관리자 권한 서비스 감지**(`adapter/claude/daemon.go`): `~/.claude/daemon.lock`의 pid가 살아 있고 그 프로세스가 관리자 권한이면, 열기·새 세션이 45초 기다리지 않고 바로 `service_elevated`(503)로 "관리자 터미널에서 `claude daemon stop --any`"를 안내한다. `/v1/info`에도 알림(`claude_service_elevated`)이 뜬다.
- **관리자로 실행 거부(N3)**: `serve`는 관리자 권한이면 시작하지 않는다. 그 아래에서 켠 세션이 모두 관리자 권한을 갖게 되기 때문이다.
- **백그라운드 실행**: `start`(창 없이 `serve`를 띄우고 끝남), `shutdown`(이름 붙은 이벤트로 멈춤 신호, 포트마다 따로. 에이전트가 폴더 서버를 Ctrl+C로 정리하고 끝날 때까지 기다림), `status`.
- **자동 시작**: `autostart on|off|status`. 이 사용자의 `HKCU\…\Run`에 `"askorus-agent.exe" start`를 넣는다. 관리자 권한이 필요 없고 일반 권한으로 켜진다. 관리자 터미널에서 켜려 하면 거부한다. 로그인할 때 콘솔 창이 잠깐 깜빡일 수 있다(콘솔 프로그램이라서).
- **`check`**: 권한, Claude Code 버전, 관리자 서비스, Remote Control을 막는 환경 변수, Tailscale(로그인 계정, HTTPS 인증서, 에이전트를 가리키는 serve 포트(없으면 비어 있는 포트를 골라 실행할 명령을 보여 줌), Funnel), 에이전트 실행·자동 시작, 짝 맺은 폰, 폴더, 절전 설정, 한 번만 할 일(`claude --rc` 동의, 푸시 설정)을 본다. 읽기만 하고, 고칠 명령은 사람이 실행한다.
- **`uninstall [-yes] [-all]`**: 묻고 나서 에이전트를 멈추고, 자동 시작을 지우고, 짝 맺은 폰을 끊고(`devices.json` 삭제), 에이전트를 가리키는 tailscale serve 포트 하나만 끈다(`tailscale serve --https=<포트> off`). 다른 serve 설정과 Claude Code는 건드리지 않는다. `-all`이면 설정 폴더도 지운다.
- **실행 중 Funnel 점검**: 1분마다 확인해서, 에이전트 포트에 Funnel이 켜지면 멈춘다.
- **절전 막기**: 설정 `"keepAwake": true`이면 bg 세션이나 폴더 서버가 도는 동안 PC가 잠들지 않게 한다(기본 꺼짐).

시험 결과:

- `go vet ./...`(Windows·Linux), `go test ./...` 통과(12개 패키지). 관리자 서비스가 있으면 아무것도 실행하지 않고 실패하는지, uninstall을 거절하면 아무것도 안 바뀌는지, 테스트가 실제 레지스트리를 건드리지 않는지 본다.
- 실제 PC:
  - `check`: 실제 설정을 맞게 읽었다(문제 0개, 주의 1개: 자동 시작 꺼짐). 한국어 Windows의 `powercfg` 출력도 읽었다.
  - 임시 설정 폴더(포트 8791)로 `start` → `status` → 다시 `start`('이미 실행 중') → `shutdown`: 창 없이 떴고, 띄운 쪽 프로세스가 끝나도 계속 돌았고, 0.4초 만에 멈췄다.
  - 폴더 서버를 켠 채 `shutdown`: 1.6초 만에 서버를 Ctrl+C로 정리하고 끝났다. 처음에는 포트만 닫힌 것을 보고 "멈췄다"고 일찍 말해서, 에이전트가 pid 파일을 쓰고 `shutdown`이 그 프로세스가 끝날 때까지 기다리게 고쳤다.
- 실제 PC에서 하지 않은 것: `autostart on`(레지스트리 등록), 실제 설정으로 `uninstall`(serve 8790을 끔). 사용자 확인 뒤에 한다.

## 12. 정한 것 (2026-10-27)

- 이 PC에 자동 시작을 등록했다: `autostart on -test-page` → `"…\.local\bin\askorus-agent.exe" start -test-page`. 폰 앱(B1)이 나오기 전까지 시험 페이지를 쓰려고 `autostart on`에 `-test-page`를 더했다.
- 이 세션이 띄웠던 에이전트를 멈추고 A5 빌드를 `start -test-page`로 다시 켰다. 사설망 주소에서 시험 페이지 200, API는 토큰 없이 401. `check`는 주의 0개.

## 13. B1 계획 (2026-10-27)

`app/`에 Expo SDK 58(React Native 0.88, TypeScript, Expo Router, 화면은 `src/app/`). 개발 중에는 폰의 Expo Go가 PC의 개발 서버(Metro 8081)에 Tailscale 주소로 붙는다. PC에 Android SDK·JDK는 깔지 않고, 설치 파일은 B2에서 EAS 클라우드로 빌드한다(Expo 계정은 사용자가 만들었다).

| 단계 | 할 일 |
| --- | --- |
| B1-1 뼈대 | Expo 프로젝트, ko/en 문구, `/v1` 클라이언트(작업·짝 맺기 다시 묻기, 끊긴 요청 다시 묻기), 연결 목록(`kind: pc`, 토큰은 보안 저장소에 따로), 단위 테스트 |
| B1-2 짝 맺기 | Tailscale 안내, QR 스캔(처음에는 `expo-camera`, 2026-11-11부터 앱의 네이티브 모듈 `app/modules/qr-scanner`: CameraX + ZXing, 폰 안에서만 읽음. expo-camera는 Google ML Kit을 넣어 진단 자료를 Google에 보내므로 뺌, #32, R-97), `askorus://pair`와 시험 페이지 링크 둘 다 읽기, PC 허용 기다리기 |
| B1-3 세션 목록·상세 | 검색, 상태 필터, 배지, 당겨서 새로 고침. 상세 시트: 열기(작업 id), 멈추기, 지우기 재확인, 이어 보기 명령 복사, 터미널·서버 세션 안내 |
| B1-4 새 세션·폴더·설정 | 폴더·이름·모델·노력 수준, 폴더 열어 두기(F10), PC 목록과 끊기, 연결 진단 |
| B1-5 오류·마무리 | 원인별 오류 화면, 여러 PC(F7), '한 번에 묻기' 탭 자리(숨김), 공식 제품 아님 문구 |

관문: 시험 페이지로 되던 것이 실제 폰의 앱에서 모두 되고, PC 두 대가 섞이지 않는다.

알아 둘 것:

- 열기 링크: 앱 안에서 `Linking.openURL(https://claude.ai/code/session_…)`이 Claude 앱으로 바로 가는지 실제 폰에서 먼저 본다. 안 되면 Android는 패키지(`com.anthropic.claude`)를 지정한다.
- 에이전트 쪽: 설정의 '끊기'가 PC의 기기 정보도 지우려면 `DELETE /v1/devices/self`가 필요하다(필드·경로를 더하기만).

B1-1 결과: `npx tsc --noEmit` 통과, `npx jest` 4개 묶음 40개 통과(클라이언트, QR 링크, 연결 저장, 문구), `npx expo-doctor` 20/20. Android 묶음이 오류 없이 만들어진다(1295개 모듈). 테스트 파일은 `*-test.ts`이고, Windows에서 `<rootDir>`가 든 testMatch가 파일을 못 찾아 `**/src/**/*-test.[jt]s?(x)`로 적었다. 템플릿의 `app/.claude/settings.json`(Expo 플러그인 켜기)과 MIT `LICENSE`는 지웠다.
- 실제 폰(2026-10-27, S23): Expo Go에서 `exp://<PC의 Tailscale 주소>:8081`로 열려 '내 PC' 첫 화면이 보였다. Windows 방화벽은 따로 손대지 않아도 됐다.
- B1-2 실제 폰(2026-10-27): PC에서 `pair` 창을 띄우고 앱으로 QR을 찍어 짝 맺었다. PC에서 y로 허용한 뒤 첫 화면에 PC가 '연결됨'으로 떴다. PC 기기 목록에 폰 이름(Android 기기 이름)으로 새 기기가 생겼고, 시험 페이지 기기와 따로 남는다.
- B1-3 실제 폰(2026-10-27): 목록이 보였고, 열기를 누르면 앱 안의 `Linking.openURL(https://claude.ai/code/session_…)`이 Claude 앱으로 바로 갔다(Android에서 패키지 지정 필요 없음). '기록만' 세션 하나가 `launch_failed`로 열리지 않았다. 원인은 그 세션의 폴더(구현 전 테스트 7의 임시 폴더)가 지워진 것이었다. 에이전트에 `session_folder_missing`(410) 오류와 `folder_missing` 배지를 더했다(필드·값 더하기만). 목록을 만들 때 멈춤·기록만 세션의 폴더가 없으면 배지를 달고 `openModes: []`, 이어 보기 명령을 비운다. 앱과 시험 페이지는 열기 버튼을 숨기고 이유를 보여 준다. 이 PC에서는 68개 중 3개(테스트 7·8 임시 폴더)가 걸렸다.
- 화면 테스트(2026-10-27): `src/test/screens-test.tsx`가 실제 화면(`src/app`)을 Expo Router의 `renderRouter`로 띄우고, 가짜 에이전트(`src/test/fakeAgent.ts`)를 붙여 사람처럼 누른다. 첫 화면, 짝 맺기(붙여넣기·딥 링크·거절·잘못된 링크), 세션 목록·필터·검색, 열기→Claude 앱 링크, 멈추기, 지우기 확인, 폴더 없음, 짝 끊김을 본다(15개, 전체 62개 통과). 테스트 파일은 `src/app` 밖에 둔다(그 안의 파일은 화면이 된다). 실제 폰 조작은 adb 무선 디버깅으로 한다(platform-tools 37.0.1, Google 서명 확인, `%USERPROFILE%\sdk\platform-tools`).
- B1-4(2026-10-27): 새 세션(`/pc/[id]/new`: 허용 폴더, 이름, 모델 기본값·opus·sonnet·haiku, 노력 수준 기본값·low…max, 시작하면 Claude 앱으로 넘김), 폴더(`/pc/[id]/folders`: 폴더마다 열어 두기 스위치, 상태·세션 수, 켜는 중이면 2초마다 1분까지 다시 묻기), 설정(`/settings`: PC 목록, 연결 진단, 끊기, 새 세션 기본값, 공식 제품 아님). 에이전트에 `DELETE /v1/devices/self`를 더했다(폰이 스스로 짝을 끊음, 다른 기기는 그대로). PC에 닿지 않을 때 끊으면 폰에서만 지우고 PC에서 지울 명령(`devices revoke <id>`)을 보여 준다. 화면 테스트 10개를 더해 전체 72개 통과, Go 테스트 모두 통과. Expo Router의 경로 타입 생성(typedRoutes)이 `src/app` 밖 파일까지 경로로 넣어 꺼 두었다. RNTL 14의 `fireEvent`는 Promise라 반드시 기다린다(안 기다리면 다음 테스트가 멈춤).
- 기록 폴더(2026-10-27 사용자 결정, 설계 rev 61): 새 세션 폴더를 PC 허용 목록뿐 아니라 대화 기록이 있는 폴더에서도 고른다. 기본으로 켜 두고 `agent.json`의 `"historyFolders": false`로 끈다. 에이전트는 기록의 작업 폴더 중 지금 있는 것을 최근 순으로 30개까지 `GET /v1/folders`에 `source: "history"`로 더한다(`source`, `lastActive` 필드를 더함). 워크트리(`.claude/worktrees` 아래), 숨긴 폴더, 이미 허용된 폴더는 뺀다. id는 경로의 SHA-256 앞 12자리에 `h-`를 붙인 값이고, 폰은 이 id로만 고른다(경로를 보내면 404). 기록 폴더에서 열어 두기를 켜면 허용 목록에 저장(`AddFolder`)하고 서버를 켠다. 끄기는 아무것도 바꾸지 않는다. 앱의 새 세션 화면은 'PC에서 허용한 폴더'와 '최근 대화한 폴더'를 나눠 보여 주고, 폴더 화면에도 최근 폴더를 따로 둔다. 이 PC에서는 기록 폴더 5개(rc-test는 이미 허용돼 4개가 새로 보임). Go 테스트(설정·어댑터·API)와 앱 테스트 74개 통과.
- B1-5(2026-10-27): 접속 실패를 원인으로 나눈다(`src/connections/reach.ts`). 401은 짝 끊김(다시 짝 맺기 버튼), 403 wrong_account는 다른 Tailscale 계정, serve가 대신 답한 502·503·504는 'PC는 켜져 있지만 에이전트가 꺼짐'(`askorus-agent start`·`autostart on` 안내), 바로 실패한 연결은 폰 쪽(Tailscale·VPN)부터, 시간 초과는 PC 쪽(꺼짐·잠듦·PC의 Tailscale)부터 확인할 것을 번호로 보여 준다. 폰은 사설망 안을 볼 수 없어 추정이므로 나머지 원인도 같이 둔다. 세션 목록에 오류 상자와 '다시 시도', 첫 화면 카드에 한 줄, 설정의 연결 진단에 같은 안내. PC가 알리는 문제(`/v1/info`의 notices: 관리자 서비스, Remote Control을 막는 환경 변수 등)를 목록 위에 띄운다. 두 번째 입구 '한 번에 묻기'는 `src/app/ask.tsx` 자리만 두고 `features.ask=false`로 숨긴다(원칙 9). 여러 PC(F7)는 PC마다 토큰이 따로 쓰이는지 화면 테스트로 본다. 앱 테스트 83개 통과, expo-doctor 20/20.

## 14. 재부팅 뒤 '보관됨' (2026-10-27)

재부팅 뒤 터미널에서 이 세션을 /resume, /rc로 쓰고 /exit한 다음 앱에서 열었더니 Claude 앱에 '보관된 세션'이 떴고, 보관을 푼 뒤에는 '끊김'이 떴다.

- 에이전트 판단은 맞았다: 터미널을 닫은 뒤라 세션은 꺼져 있었고(`claude agents`: bg, pid 없음, `done`), 플래그 없이 `--bg --resume`했다.
- 백그라운드로 다시 켜면 Claude는 그 대화의 예전 원격 링크에 다시 붙는다. 그 링크는 다시 붙기 전까지 보관 상태다. 다시 붙는 데 9~19초 걸렸다.
- 에이전트는 다시 켠 뒤 3초가 지나 프로세스가 돌면 기록 파일의 예전 링크를 돌려주는 지름길이 있었다. 그래서 앱이 아직 보관 상태인 링크를 열었다. 이 지름길을 없애고, 다시 켠 뒤에 쓰인 링크 줄(또는 세션 파일의 링크)만 받는다. 기다리는 시간은 20초에서 45초로 늘렸다.
- 앱 시트의 '다시 열기'는 예전 링크를 그대로 열었다. 멈춘 뒤 누르면 멈춘 세션의 링크라 '보관됨'이 뜨고 Claude 앱 원격 목록에도 없었다(`resume-test`로 재현). 이제 '다시 열기'도 매번 에이전트에 묻고, 멈추면 링크를 지운다.
- 시험으로 알게 된 것: 멈춘 bg 세션에 `--remote-control -n`을 붙여 재개하면 새 세션 id의 복사본이 생긴다(설계의 실행 규칙 그대로). `claude rm` 뒤에 플래그를 붙여 재개하면 복사본은 없지만 링크는 예전 것을 쓴다. 프로세스만 강제로 끄면 Claude 서비스가 곧 다시 띄운다. `claude daemon stop --any`는 bg 세션을 모두 끈다(ETF-AI 세션 포함, 사용자 허락 뒤 시험).
- 시험 세션 `resume-test`(rc-test)와 시험 중 생긴 복사본 `79ecd11b`(목록에서 숨김)가 남아 있다.

- 10-28 확인(E2E-07, PC Chrome): `claude stop`만 해도 Claude가 원격 세션을 보관하고 Code 목록에서 뺀다. 에이전트로 다시 깨우면 연결이 붙으면서 보관이 저절로 풀리고 목록에 '연결됨'으로 돌아온다. 재부팅 때의 '보관됨'은 앱이 다시 붙기 전에 링크를 연 탓이었고, 링크를 늦게 주는 고침(3ea3ddc)으로 해결됐다. 에뮬레이터는 Google Play 이미지 + Tailscale 앱으로 바꿨다(Claude 앱은 Play 프로텍트 미인증이라 로그인 불가).

## 15. B2 계획 (2026-10-28)

설치 파일은 EAS 클라우드에서 빌드한다(PC에 Android SDK·JDK를 깔지 않음, 13절). 빌드 설정과 출시 규칙은 `docs/android-release.md`에, 누가 무엇을 하는지는 작성자의 로컬 메모(`.local/play-console.md`)에 있다.

| 단계 | 할 일 |
| --- | --- |
| B2-1 빌드 설정 | `eas.json`(preview APK, production AAB, 빌드 번호는 EAS가 보관), 패키지 이름, 쓰지 않는 권한 빼기, 설치본에서만 드러나는 설정을 UT로 지키기 **(완료)** |
| B2-2 첫 빌드 | 사용자가 Expo에 로그인한 뒤 `eas init`, preview APK를 폰에 설치해 MT-01~08 |
| B2-3 Play | 개발자 등록, 앱 만들기, 서비스 계정 키, production AAB를 내부 테스트에 올리기 |
| B2-4 1주일 사용 | Play에서 받은 앱으로 매일 쓰고, 문제는 회귀 표에 적고 고친다 |

B2-1 결과:

- `npx expo prebuild`로 Android 프로젝트를 만들어(빌드는 하지 않고 확인 뒤 지움) 매니페스트를 봤다. Expo가 기본으로 넣는 저장소 읽기·쓰기, 다른 앱 위에 그리기, 진동 권한을 `blockedPermissions`로 뺐다. 남는 권한은 카메라와 인터넷이다.
- prebuild가 `userInterfaceStyle`에는 `expo-system-ui`가 필요하다고 경고했다. 없으면 설치본은 늘 밝은 화면이다. Expo Go에서는 보이지 않던 문제라 `expo-system-ui`를 더하고 `src/config-test.ts`로 지킨다(R-14).
- SDK 58의 새 패치(`expo` 58.0.20 등)로 맞췄다(expo-doctor 20/20).
- 패키지 이름은 `app.askorus`(2026-10-28 사용자 확정).

B2-2(2026-10-28): `eas init`으로 `@heeodev/asksemble`을 만들었다. 첫 preview 빌드 때 EAS가 서명 키를 클라우드에서 만들었고(PC에 keytool 없음), versionCode는 1에서 시작한다. 올린 파일은 1.6MB다(`.local`·비밀값은 gitignore로 빠짐). 빌드는 19분 만에 끝났다(0.1.0, versionCode 1). 다음은 폰에 설치해 MT-01~08.
- 개인정보처리방침 초안 `docs/privacy.md`(한국어·영어). 공개 주소는 아직 없다.

## 16. PATH (2026-10-28)

`.local\bin`이 PATH에 없어 터미널에서 `askorus-agent pair`가 안 됐다(사용자 지적). 이 PC는 사용자 PATH(HKCU)에 `.local\bin`을 넣었고, 배포판에서도 되도록 `path` 명령을 더했다. 설계의 'PC 설치 흐름' 5번과 지우기에 PATH를 더했다(rev 63).

- `askorus-agent path on|off|status`: 이 exe가 있는 폴더를 이 사용자의 PATH(`HKCU\Environment`의 `Path`)에 넣고 뺀다. 관리자 권한이 필요 없고 시스템 PATH는 건드리지 않는다. 다른 항목은 순서와 적힌 그대로 두고, 값의 종류(REG_SZ·REG_EXPAND_SZ)도 지킨다. 같은 폴더를 대소문자·끝의 `\`·따옴표·`%LOCALAPPDATA%`가 달라도 같은 것으로 본다. 바꾼 뒤 Windows에 알려(WM_SETTINGCHANGE) 새로 연 터미널부터 적용된다.
- exe가 내려받기 폴더나 임시 폴더에 있으면 계속 둘 폴더로 옮기라고 알린다.
- `check`는 PATH에 없으면 주의로 `path on`을 안내하고, `uninstall`은 PATH 항목도 뺀다.
- 배포판 설치 순서(D 단계의 설치 문서에 쓴다): exe를 `%LOCALAPPDATA%\Programs\Askorus`에 둔다 → `askorus-agent.exe path on` → 새 터미널에서 `askorus-agent autostart on`, `check`, `pair`. 2026-11-09(#37): `scripts/install.ps1`(배포판의 `install.ps1`, `irm … | iex` 한 줄)이 exe를 받아 SHA-256을 보고 이 폴더에 둔 뒤 `askorus-agent setup`을 돌린다. setup은 위 순서를 묶은 것이다: 권한·폴더·PATH → AI 프로그램(Claude Code·Codex·OpenCode 중 하나 이상. 2026-11-10 사용자 결정으로 Claude Code는 꼭 있지 않아도 됨: 없으면 '내 PC' 세션에는 필요하다고 알리고 Claude Code 팁은 빼며, 하나뿐이면 종합 답변·토론은 둘 이상일 때라고 알림, 하나도 없을 때만 멈춤) → Tailscale(HTTPS, serve가 안 됐으면 설정을 보이고 [y/N]으로 물어 y면 setup이 에이전트 포트 하나만 켬, 그냥 Enter면 직접 실행하고 Enter. 2026-11-09 사용자 결정) → 켜기·로그인할 때 켜기 → 짝 맺기(짝 맺은 기기가 없을 때). 다시 돌리면 된 단계는 건너뛴다. 스크립트를 다시 돌리면 업데이트(돌던 에이전트를 멈추고 바꾼 뒤 다시 켬, 옛 exe는 `askorus-agent.prev.exe`). 배포 파일은 `scripts/release.ps1`(판 번호, -trimpath, exe 안 경로 검사, `SHA256SUMS.txt`). 나중에 winget(portable)으로 내면 winget이 PATH를 맡는다.
- 시험: `pathenv_test.go`(문자열만, 실제 PATH는 안 건드림), uninstall 테스트는 PATH 빼기를 가짜로 바꾼다. 실제 PC에서 임시 폴더의 빌드로 on → on(이미 있음) → status → off를 돌려 PATH가 원래 값 그대로 돌아온 것을 봤다.
- `.local\bin`에 배포(2026-10-28): 열어 둔 폴더 서버가 없는 것을 보고 `shutdown` → 교체 → `start -test-page`. `check` 주의 0개(PATH ok), Tailscale 주소의 `/v1/info`는 토큰 없이 401. 예전 빌드는 `askorus-agent.prev.exe`로 남겼다.

## 17. 열어 두기를 꺼도 Claude 앱에 폴더가 남음 (2026-10-28, MT-06)

설치본으로 MT-06을 하다 찾았다. 폴더 열어 두기를 꺼도 Claude 앱의 PC 목록에 그 폴더가 남고, 거기서 만든 새 세션('테스트 안녕')이 '연결 중…'에 머물렀다.

- 에이전트는 서버를 제대로 껐다(Ctrl+C, 남은 프로세스 없음). Claude Code(2.1.312)는 일반 종료 때 늘 환경을 지우지 않고 오프라인으로만 표시한다(`Environment preserved`). 지우는 것은 오류나 조직 정책으로 끝날 때뿐이고 고르는 옵션은 없다.
- 끈 뒤 약 4시간(`BRIDGE_POINTER_TTL_MS` 14,400,000) 안에 그 폴더에서 다시 켜면 같은 환경에 다시 붙는다. 실제로 다시 켜자 10초 안에 기다리던 세션이 시작됐고, 처음 켤 때 미리 만든 세션도 새로 만들지 않고 다시 붙었다. 4시간이 지나면 새 환경으로 켜져 기다리던 세션은 시작되지 않는다(실행 파일의 코드로 읽은 것이고 4시간을 기다려 보지는 않았다). 끌 때 돌던 세션을 이어 주는 시간은 15분(`PERSISTED_SESSION_RESUME_WINDOW_MS`)이다.
- 미리 만든 세션을 없애려고 `--no-create-session-in-dir`를 시험했다. 이 폴더에 예전 서버의 `bridge-pointer.json`이 있으면 'This folder is already served by a terminal `claude remote-control` on this device'로 바로 끝나서 켜지지 않았다(세 번 모두). 옵션 없이는 같은 상황에서 바로 켜졌다. 그래서 쓰지 않는다(사용자가 고른 2번을 되돌림).
- 앱 폴더 화면 위에 꺼질 때의 동작을 적고(약 4시간), 방금 끈 폴더 카드에 'Claude 앱 목록에는 아직 남아 있음'을 띄운다(R-15). 두 번째 preview APK(빌드 d25950af)를 폰에 덮어 설치해 화면 위 문구가 보이는 것을 사용자가 확인했다(10-28). 끈 직후 카드 문구는 19:31 확인 뒤에 본다.
- claude.ai에서 본 것: 15:18에 끄고 15:30까지는 목록에 그대로(표시 없음), 16:07에는 같은 목록에 '오프라인' 표시와 새 세션 화면의 '기기가 오프라인 상태입니다' 경고. 다른 원격 세션은 계속 '연결됨'.
- 19:31(끈 지 4시간 13분, 그사이 다시 켜지 않음, 포인터 환경 id 그대로): 환경 목록에서 'Remote Control' 항목이 통째로 없어졌고 `/code`는 GitHub 연결 안내로 넘어가며 기본 환경이 `Default`(클라우드)로 바뀌었다. 세션 '테스트 안녕'·`rc-test`는 목록에 'Remote Control · 오프라인'으로 남고, 열면 '다시 연결되면 이 세션이 재연결됩니다'. 사라진 시각은 16:07과 19:31 사이라 4시간과 맞는지는 확정하지 못했다. 이에 맞춰 화면 위 문구에 '약 4시간 뒤 Claude 앱 목록에서도 빠진다'를 더했다.

## 18. 정한 것: 배포는 미루고 2차·Phase 2로 (2026-10-28)

사용자 결정: Windows PC + Android 폰으로 개발을 먼저 하고, 배포 계획은 Phase가 더 지난 뒤 생각한다. 설계 '단계별 계획'에 반영(rev 64).

- 미룸: B2-2의 남은 확인(MT-05 재부팅, MT-08 기본 카메라 QR), B2-3 Play 등록·업로드, B2-4 1주일 사용 관문, C(iOS), D(macOS·Linux, 서명·공증), 공개.
- 다음: E(2차: F8, F9, `tsnet`) → Phase 2.
- 앱은 지금처럼 EAS preview APK를 폰에 바로 설치해 쓴다. 개인 계정의 비공개 테스트 조건(12명, 14일)은 `docs/android-release.md`에, Play 등록 절차는 작성자의 로컬 메모(`.local/play-console.md`)에 둔다(2026-11-10 나눔).
- 테스트 단계(`docs/testing.md`)는 그대로 지킨다. MT는 단계를 마칠 때 실제 폰에서.

## 19. F8 최근 대화 미리보기 계획 (2026-10-28)

설계 F8: 세션의 마지막 질문과 답 몇 줄을 읽기 전용으로 보여 준다. 폰에서 세션을 열기 전에 "이게 무슨 세션이었지"를 알게 하는 것이 목적이다.

| 단계 | 할 일 |
| --- | --- |
| F8-1 에이전트 | 기록 파일 끝에서 거꾸로 읽어 마지막 질문·답을 뽑는 읽기 함수(어댑터 안), `GET /v1/sessions/{id}/preview`, capability `preview` |
| F8-2 앱 | 세션 상세 시트에 '최근 대화' 영역(시트를 열 때 불러옴, 못 불러오면 조용히 숨김), ko/en 문구 |
| F8-3 시험 | UT·IT·ST, test-live(rc-test 세션), E2E 흐름 하나, MT |

뽑는 규칙(기록 형식은 10-28 rc-test 기록으로 확인, 줄 종류와 블록 종류만 셈):

- 질문 = `type: user`이고 `message.content`가 글자인 줄. 도구 결과(`tool_result`), `isMeta`, `isSidechain`, 명령 출력(`<command-…>`, `<local-command-…>`로 시작) 줄은 뺀다.
- 답 = 그 질문 뒤 `type: assistant` 줄들의 `text` 블록. `thinking`은 보내지 않는다. `tool_use`는 내용 없이 "도구를 n번 썼음"만 센다.
- 큰 기록(이 PC에서 가장 큰 것 약 38MB)도 끝에서 최대 1MB만 읽는다. 쓰는 중인 마지막 줄은 읽을 수 있으면 쓴다(목록 수집기와 같은 규칙).
- 길이: 질문 300자, 답 600자에서 자르고 `truncated`를 단다. 응답 예: `{"turns":[{"role":"user","text":"…","at":"…"},{"role":"assistant","text":"…","tools":2}],"truncated":false}`.

지킬 것:

- 대화 내용이 밖(폰)으로 나가는 첫 API다. 짝 맺은 기기 토큰이 있어야 하고, 응답 본문은 로그에 남기지 않는다(logx가 이미 `content`·`prompt` 키를 지움. 미리보기 응답 키도 테스트로 고정). 폰은 화면에만 보이고 저장하지 않는다.
- 로그인 정보 파일은 여전히 열지 않는다(N10). 읽는 것은 지금도 읽는 기록 파일뿐이다.
- `/v1`에 경로와 capability를 더하기만 한다(원칙 4). 예전 앱은 모르는 capability를 무시한다.

정한 것(2026-10-28, 사용자가 추천대로): 마지막 질문 1개 + 그 답, 세션 시트에만, 도구 사용 횟수는 보임.

F8-1·F8-2 결과(2026-10-28):

- 에이전트: `core.Previewer`·`core.Preview`(`internal/core/preview.go`), capability `preview`(claude 없이도 기록만 읽으므로 늘 알림), `GET /v1/sessions/{id}/preview`(짝 맺은 기기만, `Cache-Control: no-store`, 요청 로그에는 경로·상태만). 읽기는 `adapter/claude/preview.go`: 기록 폴더에서 `<uuid>.jsonl`을 찾아 끝 1MB만 읽는다.
- 실제 기록 모양을 세어 보니(내용은 보지 않음) 끝부분 사용자 줄은 대부분 도구 결과였고, 백그라운드 작업 알림(`<task-notification>`)도 사용자 줄로 기록된다. 사람이 쓴 게 아니라 질문에서 뺀다.
- 앱: 세션 시트에 '최근 대화'(질문 · Claude · 도구 n번 사용 · 아직 답이 없음). 있으면 예전 '마지막 질문' 줄을 대신하고, 못 읽거나 예전 에이전트면 예전처럼 보인다. 폰에 저장하지 않는다.
- 도구 종류(10-29, 사용자 요청): 횟수만으로는 뜻이 안 와닿아 종류별로 묶는다. 에이전트는 도구 이름(입력·결과는 보지 않음)을 코드로 바꿔 `toolKinds`(많은 순)로 보낸다: read(Read), edit(Edit·Write 등), run(Bash·PowerShell 등), search(Grep·Glob), web(WebFetch·WebSearch), agent(Task), other(MCP 도구 등 나머지). 앱은 "도구: 명령 실행 3 · 파일 읽기 2"로 보이고, 모르는 코드는 코드 그대로, `toolKinds`가 없는 예전 에이전트는 "도구 n번 사용"으로 보인다.
- 시험: UT(`preview_test.go` 6개, API `preview_test.go` 2개), IT-10, LT-04(실제 기록 40개, 가장 느린 것 16ms), ST `preview-test.tsx` 4개. E2E 흐름은 아직 없다(시험 세션은 질문이 없어 볼 것이 없음). MT는 다음 APK에서.

## 20. 정한 것: F9 미룸, Phase 2로 (2026-10-29)

- F9(우리 쪽 알림)는 미룬다. 알릴 대표 사건인 에이전트 꺼짐·PC 잠듦 때는 에이전트가 푸시를 보낼 수 없고, Expo 푸시는 N1(외부 요청 없음)을 깨며 Expo Go로 확인할 수 없다. 하게 되면 폰이 백그라운드에서 PC를 확인해 로컬 알림을 띄운다(설계 rev 65).
- `tsnet`도 배포와 함께 미룬다. 다음은 Phase 2(`docs/phase2-plan.md`). Phase 3를 먼저 하지 않는 이유는 그 문서 1절.

## 21. macOS·Linux 에이전트를 앞당김 (#52, 2026-11-11)

2절의 D 단계(macOS·Linux 에이전트)를 앞당겨 단계로 나눠 한다(메인테이너: "macOS·Linux 에이전트를 이슈로 등록하고, WSL에서 1단계부터 시작하자"). Claude Code는 macOS에서 쓰는 사람이 많고, 비공개 테스트에 참여할 사람 중에도 macOS를 쓰는 사람이 있다. 서명·공증과 '구현 전 테스트 5'는 여기에 넣지 않는다.

- **단계**: 1 터미널에 `askorus-agent serve`를 켜 두고 쓰기(짝 맺기, 묻기, 세션 목록) → 2 백그라운드 실행(`start`·`shutdown`·`status`), 로그인할 때 켜기(macOS launchd, Linux systemd), 셸 설치 스크립트, `setup`, 배포판 실행 파일 → 3 폴더 열어 두기(서버 모드의 터미널 흉내).
- **지금 상태(1단계, 진행 중)**: 에이전트는 macOS·Linux용으로 빌드되고, Linux(WSL2 Ubuntu 24.04)에서 `go test ./...`가 통과한다. macOS는 GitHub의 실행 환경에서 돌린다(`.github/workflows/agent-unix.yml`: ubuntu, macOS Apple Silicon, macOS Intel에서 vet·test·build, 가짜 AI 프로그램만 쓰고 실제 AI·Tailscale·비밀값은 쓰지 않는다). 2026-11-12에 Linux와 macOS 26(Intel)에서 20개 묶음이 모두 통과했다. Apple Silicon 실행 환경은 그날 세 번 모두 배정되지 않아(GitHub가 15분 뒤 작업을 취소) 결과가 없다. 같은 날 Linux(WSL2)에서 실제 Claude Code 2.1.322, Codex 0.167.1, OpenCode 2.2.7로 실제 AI 테스트를 돌렸다: LT-01 정보, LT-04 미리 보기, LT-05 묻기와 이어서 묻기, LT-08 종합 답변, LT-09 질문 다듬기, LT-11 토론, LT-12 대화 기록과 이어서 묻기, LT-13 사회자에게 묻기, LT-15 @경로 막기가 통과했다. LT-02 세션 열고 닫기도 아래 두 가지를 고친 뒤 통과했다(신뢰하지 않은 폴더는 Windows와 같게 `workspace_not_trusted`로 알린다). LT-03 폴더 열어 두기는 3단계다. 폰(Galaxy S10)에서 Linux의 에이전트와 짝을 맺어 세션 목록과 묻기(세 AI의 답과 종합 답변)까지 확인했다. 폰 한 대에 Windows의 에이전트와 Linux의 에이전트를 같이 짝 맺어 두고 골라 쓸 수 있다. 실제 Mac에서의 확인은 아직이다.
- **1단계에서 고친 것**:
  - AI 프로세스를 묶어서 끄기(`internal/proc/proc_other.go`): Windows의 작업 개체가 하던 일을 프로세스 그룹으로 한다. 묻기를 멈추거나 시간이 다 되면 AI가 띄운 프로세스까지 끝난다. 전에는 Windows가 아니면 자식 프로세스가 남을 수 있었다.
  - Tailscale 명령 찾기(`internal/tailnet`): PATH에 없으면 macOS는 앱 안의 실행 파일(`/Applications/Tailscale.app/Contents/MacOS/Tailscale`)을 쓴다. Tailscale 문서를 따른 것이고 실제 Mac에서 확인해야 한다.
  - 안내 문구: `check`의 '에이전트가 돌고 있지 않습니다'가 `start`가 없는 운영체제에서는 `serve`를 가리킨다. `status`와 `setup`은 그 운영체제에서 아직 안 되는 것과 대신 할 일을 말한다.
  - 테스트: 자식 프로세스가 남지 않는지를 모든 운영체제에서 본다(전에는 Windows에서만). Windows의 `codex.cmd`·`codex.exe`를 전제한 테스트와 경로 대소문자 테스트를 운영체제별로 나눴다(Windows는 경로를 대소문자 없이 비교하고, 그 밖에서는 다른 대소문자가 다른 폴더다).
  - 묻기 폴더를 실제 경로로(`internal/config`의 `AskFolder`, R-98): 첫 macOS 실행에서 찾았다. macOS는 임시 폴더가 링크 뒤에 있고(`/var`는 `/private/var`), AI 프로그램은 자기가 돈 폴더를 실제 경로로 적는데 에이전트는 폴더를 글자로 비교한다. 그래서 링크가 낀 묻기 폴더의 대화가 다른 폴더의 것으로 보였다. Windows가 아니면 묻기 폴더의 링크를 풀어서 쓴다(아직 없는 폴더는 있는 데까지). 허용 폴더와 숨긴 폴더는 그대로라, 링크가 낀 경로를 허용 폴더로 넣었을 때는 실제 Mac에서 따로 본다.
  - 프로세스가 살아 있는지 보기(`adapter/claude`의 `processAlive`): Windows가 아니면 늘 '죽음'이라 Claude Code의 세션 파일(`~/.claude/sessions/<pid>.json`)을 모두 버리고 있었다. Linux는 `/proc/<pid>/stat`으로 보고 시작 시각(22번째 칸, Claude Code가 `procStart`에 적는 값)까지 맞춘다. macOS는 pid만 본다(거기서 `procStart`를 어떻게 적는지 실제 Mac에서 본 뒤에 맞춘다).
  - 멈춘 뒤 프로세스가 끝날 때까지 기다리기(R-99): `claude stop`은 프로세스가 끝나기 전에 돌아온다(Linux에서 약 1.2초 더 살았다). 그 사이 `claude agents`에는 pid가 없고 세션 파일도 이미 지워져 있어, 바로 깨우면 Claude Code가 "이미 돌고 있다"며 세션을 복사해 새로 띄웠다. 멈추기 전에 세션 파일에서 pid와 시작 시각을 읽어 두고, 그 프로세스가 사라진 뒤에 멈추기를 끝낸다. Windows에도 같은 코드가 돈다.
  - Linux에서 Tailscale 설정을 바꾸는 명령은 관리자 권한이 있어야 한다(`tailscale serve`가 sudo 없이 거절됨). 에이전트가 알려 주는 명령이 Linux에서는 `sudo tailscale ...`로 나온다.
  - macOS의 파일 시스템은 기본이 대소문자를 가리지 않고 닮은 글자(켈빈 기호 K)도 같은 이름으로 본다. 에이전트의 폴더 비교는 Windows가 아니면 글자 그대로라, 다른 표기로 적힌 같은 폴더를 다른 폴더로 본다(판정 대화를 덜 지우는 쪽이라 안전하다). OpenCode 판정 대화 정리 테스트는 그런 파일 시스템에서 닮은 이름 대신 분명히 다른 폴더를 쓴다.
- **2·3단계(2026-11-12, 만듦)**: Windows에서 되는 것이 macOS와 Linux에서도 되게 했다(메인테이너: "Windows와 동일하게 다른 OS도 똑같은 설명과 설치방법 설치파일 등등 windows에서 되는건 똑같이 지원되도록 해"). 이제 '지금은 Windows에서만'이라고 말하는 명령은 없다.
  - `start`·`shutdown`·`status`(`cmd/askorus-agent/control_unix.go`): Windows의 이름 붙은 이벤트 자리에 포트별 잠금 파일(`<캐시 폴더>/Askorus/agent-<포트>.lock`)을 쓴다. `serve`가 도는 동안 잠금을 쥐고 안에 자기 pid를 적는다. 잠금이 걸려 있어야 '이 사용자의 에이전트가 돈다'고 본다(죽은 뒤 남은 파일은 잠금이 없다). `shutdown`은 그 pid에 SIGTERM을 보내고 `serve`는 이를 깨끗이 끝내라는 요청으로 받는다. `start`는 `serve`를 새 세션으로 떼어 낸다.
  - `autostart`: Linux는 systemd 사용자 단위(`~/.config/systemd/user/askorus-agent.service`), macOS는 LaunchAgent(`~/Library/LaunchAgents/app.askorus.agent.plist`). 이 사용자만, 일반 권한(N3). 둘 다 `serve`를 앞에서 돌린다(그 시스템들이 바라는 방식). 켠 터미널의 PATH를 파일에 같이 적는다: 로그인할 때 뜨는 프로그램은 시스템 PATH만 받는데 AI 프로그램은 `~/.local/bin`, Homebrew 같은 곳에 있다. `ASKORUS_AGENT_DIR`도 있으면 같이 적는다. macOS는 Windows의 Run 키처럼 파일만 쓰고 다음 로그인부터 적용된다. Linux는 systemd가 받지 않으면 파일을 남기지 않는다. 아무도 로그인하지 않는 컴퓨터는 `loginctl enable-linger`.
  - `path`: 쓰는 셸의 시작 파일(zsh `.zshrc`, bash `.bashrc`(macOS는 `.bash_profile`), fish는 자기 파일, 그 밖은 `.profile`)에 표시 줄과 PATH 줄 두 줄을 넣고, `path off`가 뺀다. 터미널의 PATH에 이미 있는 폴더(대부분의 Linux에서 `~/.local/bin`)는 아무것도 하지 않는다.
  - `pair`의 c + Enter: macOS는 `pbcopy`, Linux는 `wl-copy`·`xclip`·`xsel` 중 있는 것. 링크는 표준 입력으로 넘겨 명령줄에 남지 않는다. `keepAwake`는 `caffeinate`·`systemd-inhibit`, `check`의 절전 경고는 macOS에서 `pmset`을 읽는다. root는 관리자로 본다(`setup`·`autostart on`이 거절).
  - 폴더 열어 두기(`adapter/claude/pty_unix.go`): Linux와 macOS의 터미널 흉내(PTY). 폴더 서버를 자기 세션의 머리로 띄우고, Ctrl+C는 터미널에 0x03을 쓰는 것이며, 죽일 때는 세션 전체를 끝낸다. 그동안 Windows에서만 돌던 폴더 서버 테스트가 두 시스템에서도 돈다.
  - Remote Control 동의(R-100): 실제 Claude Code에서 찾았다. Remote Control을 한 번도 켜지 않은 PC에서는 폴더 서버가 'Enable Remote Control? (y/n)'을 묻고 기다려서, 폴더가 '켜는 중'으로 영원히 남았다(Windows도 같다). 켤지는 사람이 정할 일이라 에이전트는 답하지 않는다. Ctrl+C를 누르고 할 일을 알려 주며('PC의 터미널에서 `claude remote-control`을 한 번 실행해 y로 답하세요'), 신뢰하지 않은 폴더처럼 1분 뒤에야 다시 해 본다.
  - 설치: `scripts/install.sh`(`curl -fsSL .../install.sh | sh`). `install.ps1`과 같은 순서다: 내 시스템용 에이전트를 받아 `SHA256SUMS.txt`와 맞춰 보고 `~/.local/bin`에 두고 `setup`을 돌린다. 다시 돌리면 업데이트(돌던 에이전트를 멈추고, 옛 것을 `askorus-agent.prev`로 두고, 다시 켠다). sudo로는 돌지 않는다. 파이프로 들어온 경우 `setup`은 터미널(`/dev/tty`)에서 답을 받는다.
  - 배포 파일(`scripts/release.ps1`): `askorus-agent-windows-amd64.exe`, `askorus-agent-darwin-arm64`·`-darwin-amd64`, `askorus-agent-linux-amd64`·`-linux-arm64`, `install.ps1`, `install.sh`, `SHA256SUMS.txt`. 실행 파일마다 이 PC의 값이 없는지 본다.
  - 확인: Linux(WSL2)에서 Go 테스트, `scripts/test-install.sh`, `scripts/test-unix.sh`(실제 systemd로 켜고 끄기 포함), 실제 Claude Code로 폴더 서버를 띄워 동의 질문과 안내를 봤다. macOS는 GitHub의 macOS 26 Intel 실행 환경이 Go 테스트, 설치 스크립트, 실제 launchd(파일을 올려 에이전트가 뜨고, 끄면 다시 뜨지 않는 것)를 돌린다.
- **실제 Mac에서 사람이 봐야 하는 것**(자동 점검으로는 못 본다): macOS의 Tailscale(명령 위치, `tailscale serve`), 실제 AI 프로그램으로 묻기, Claude Code의 백그라운드 세션과 원격 링크, 세션 파일의 시작 시각 형식(지금은 pid만 본다), 브라우저로 받은 실행 파일의 차단, Apple Silicon(GitHub의 실행 환경이 배정되지 않아 Intel에서만 돌렸다).
- **개발 PC에서 Linux로 돌려 보기**: WSL 안에 Go를 사용자 폴더에 두고(관리자 권한 없이), 워크트리의 `agent`를 WSL의 파일 시스템으로 복사해 `go test ./...`를 돌린다(`/mnt`에서는 파일 권한이 실제와 다르다). 임시 폴더(`TMPDIR`)를 링크 뒤에 두고 한 번 더 돌리면 macOS에서 걸릴 경로 문제를 Linux에서 미리 본다.

## 22. PC를 여러 대 쓸 때 (#53, 2026-11-12)

폰 하나에 PC를 둘 이상 짝 맺어 쓰면(F7) 어느 PC를 쓰는지 알기 어려웠다. #52로 Linux 에이전트를 같은 폰에 더 짝 맺어 쓰다가 나온 의견이다(메인테이너: "서랍에서 대화를 바꾸면 PC가 자동으로 바뀌는 거구나. 유저는 상황을 모르게 될거 같은데 팝업(알림)을 띄우면 어때? … 팝업(알림)을 띄우려면 PC를 구별할 수 있어야 할거 같아"). 안 여섯 개를 이슈 하나로 두고 1~3부터 만들었다.

- **대화는 물은 PC에 묶인다(전부터)**: 토론과 이어서 묻기는 그 PC에 있는 AI 대화를 이어 쓴다. 그래서 서랍에서 다른 PC의 대화를 열면 현재 PC가 그 PC로 바뀌고, 현재 PC를 바꾸면 묻기 화면은 새 대화가 된다.
- **1 PC 구별(만듦)**: PC의 이름은 그 컴퓨터의 호스트 이름이라 두 PC가 같은 이름일 수 있다(Windows와 그 안의 WSL).
  - 운영체제: 에이전트가 `/v1/info`의 `os`로 알려 주는 값을 연결에 같이 저장한다(`Connection.os`. 짝 맺을 때, 그리고 그 전에 짝 맺은 PC는 처음 답할 때). Windows, Linux, macOS로 보여 준다.
  - 보여 주는 규칙(`src/connections/label.ts`): PC가 하나면 이름만. 둘 이상이면 이름 옆에 운영체제, 다른 PC와 이름이 같으면 주소의 첫 마디도('Linux · desktop-wsl'). PC 고르기 시트는 전처럼 주소 전체를 보여 주고 그 앞에 운영체제를 붙인다. 쓰는 곳: PC 고르기 시트, 설정의 짝 맺은 PC 목록, '내 PC' 탭 머리, 서랍 아래의 PC 줄, 묻기 화면의 시트 부제와 PC 줄, 짝 끊기 확인창.
  - 이름 바꾸기: 설정 → PC → '이름 바꾸기'(`/pc/[id]/rename`). 이름은 이 폰에만 저장하고 PC에는 알리지 않는다. 40자까지, 빈 이름은 저장하지 않는다. 사람이 바꾼 이름은 같은 PC와 다시 짝 맺어도 남는다(`Connection.named`).
- **2 바뀔 때 알림(만듦)**: 대화를 열어 현재 PC가 바뀌면 묻기 화면의 PC 줄이 5초 동안 '이 대화를 물은 PC로 바꿨습니다: 이름'으로 바뀐다. 눌러서 닫는 창은 쓰지 않는다(대화를 열 때마다 닫아야 한다). 손으로 PC를 고른 때는 알리지 않는다.
- **3 묻기 화면의 현재 PC(만듦)**: PC가 둘 이상일 때만 헤더 아래에 PC 줄을 둔다(`src/ui/PCLine.tsx`). 누르면 PC 고르기 시트가 열린다. Phase 2 설계의 'PC가 둘 이상이면 위에 칩'을 이 줄로 한다. 입력칸 위는 토론 진행 줄과 이어서 묻기 줄이 올라오는 자리라 피했다.
- **4 답하지 않는 PC(만듦)**: 오류 카드(`src/ui/ReachError.tsx`)가 PC가 둘 이상이면 어느 PC인지 말하고('내 PC: 이름') '다른 PC 고르기'를 둔다. 에이전트를 켜는 방법은 어느 운영체제나 같다(`askorus-agent start`, #52의 2단계부터). 빈 묻기 화면에서 카드가 내비게이션 바에 걸리던 것을 고쳤다(입력칸이 없을 때는 목록이 내비게이션 바 위에서 끝난다). 답하지 않던 PC는 화면이나 앱으로 돌아올 때 한 번 다시 묻는다.
- **5 기다림은 같은 PC 안에서만(만듦)**: 뒤에서 답을 받는 대화가 있으면 새 질문이 기다리는 규칙(#23)을 그 대화가 같은 PC의 것일 때만 적용한다. 다른 PC는 따로 답한다. 전에는 PC를 가리지 않아, 한 PC에 보낸 질문이 다른 PC의 일이 끝날 때까지(한 번은 약 165초) 기다렸다.
- **6 현재 PC의 것이 아닌 대화(만듦)**: 화면의 대화가 현재 PC에서 물은 것이 아니면 읽기만 된다. 이어서 묻기 칸, 토론, 종합, 다시 시도, 이 AI에게만이 없고, 현재 PC로는 아무것도 보내지 않는다. 그 PC와의 짝이 끊긴 경우는 '이 대화를 물은 PC와의 짝이 끊겨서 볼 수만 있습니다. 그 PC와 다시 짝 맺으면 이어서 물을 수 있습니다'를 보여 준다. 그 PC가 짝 맺어져 있으면(대화를 연 채로 다시 짝 맺은 경우) '그 PC로 바꾸기'를 둔다. 전에는 이어서 물으면 질문과 앞의 결론이 현재 PC로 갔고 AI마다 'PC가 이 대화를 찾지 못했습니다'가 나왔다.
  - 다시 짝 맺으면 잇기: 짝을 끊을 때 그 PC의 id와 주소(호스트, 포트)만 따로 적어 두고(토큰과 이름은 지운다, 가장 최근 20대), 같은 주소로 다시 짝 맺으면 그 id를 돌려준다(`ConnectionStore`의 `connections.gone.v1`). 그래서 그 PC에서 물은 대화가 다시 그 PC의 것이 된다.
  - 짝을 끊을 때 묻기 설정의 '현재 PC'가 그 PC였으면 같이 지운다. 다시 짝 맺은 PC가 저절로 현재 PC가 되지 않게 하려는 것이다(R-94: 현재 PC는 사람이 고를 때만 바뀐다).

## 23. 앱 안에서 문의하기 (#55, 2026-11-12)

앱 안에서 프로젝트에 연락할 길이 답의 신고(#50)뿐이었다(메인테이너: "신고 기능말고 사용자가 문의, 제안, 버그등 우리에게 연락하려면 어떻게해?"). 설정 › 정보 묶음에 '문의하기'를 둔다.

- 누르면 시트가 열리고 두 길을 준다(`src/ui/ContactSheet.tsx`). 서버가 없으므로 앱이 스스로 보내는 것은 없다.
- **메일 쓰기**: 메일 앱이 열리고 받는 주소(신고와 같은 프로젝트 메일), 제목 머리 '[Askorus] ', 적을 자리, 앱 판과 운영체제 한 줄이 미리 적힌다. 메일 앱을 열지 못하면 주소를 보여 주고 복사하게 한다. 계정이 없어도 되고 공개되지 않는다.
- **GitHub에 쓰기**: 새 이슈 화면(버그·제안 양식)을 연다. 공개되고 GitHub 계정이 필요하다고 알린다.

## 24. 방어 한 겹 더 (#43~#47, 2026-11-12, 판 0.2.2)

공개 전 보안 점검(2026-11-10)에서 나온 낮은 위험도의 다섯 가지를 한 번에 고쳤다. 지금 뚫리는 길이 있어서가 아니라 한 겹을 더 두는 일이다.

- **잠금은 토큰이 맞지 않는 요청에만(#43)**: 틀린 요청이 쌓이면 걸리는 10분 잠금보다 토큰 확인을 먼저 한다. 짝 맺은 폰은 남이 쌓은 틀린 요청 때문에 잠기지 않는다.
- **로그에 대화의 글이 남지 않게(#44)**: `claude` 실행 오류에는 하위 명령과 옵션 이름만 적고 값(세션 이름 등)은 적지 않는다. 폴더 서버가 끝났을 때 화면의 마지막 줄들은 폰에만 보내고 `agent.log`에는 까닭만 남긴다(N8).
- **열어 둔 폴더(#45)**: 기기를 끊어도 열어 둔 폴더는 이 PC의 설정이라 남는다. 닿는 길은 Askorus가 아니라 Claude의 앱이다. `devices revoke`가 몇 개가 켜져 있는지와 할 일을 알린다. 폰에서 열어 둘 수 있는 폴더는 8개까지다(`too_many_folder_servers`).
- **에이전트(#46)**: 숨긴 폴더의 세션은 id로도 열기·멈추기·지우기·미리보기가 안 된다(404). Funnel을 거쳐 온 요청은 Tailscale이 붙이는 표시(`Tailscale-Funnel-Request`)로 바로 거절하고, Funnel 감시가 `tailscale`을 읽지 못하면 로그에 남긴다. `devices revoke`는 id가 맞는 기기를 이름보다 먼저 쓴다.
- **답 속 링크(#47)**: 링크의 글이 다른 사이트의 주소를 말하면 누를 때 '링크 열기' 시트로 실제 주소를 보여 주고 묻는다. 어느 링크든 길게 누르면 실제 주소를 보고 복사할 수 있다(`src/ui/LinkSheet.tsx`, `linkCheck.ts`). 글이 주소 모양이 아닌 링크는 전처럼 한 번에 열린다.
- **수식 화면(#47)**: 페이지마다 새 nonce가 붙은 스크립트 하나만 돌고(`'unsafe-inline'`을 뺌), 수식 페이지가 아닌 주소가 열리기 시작하면 WebView를 없애고 수식을 적힌 대로 보여 준다.
- **`askorus://` 스킴은 그대로 둔다(#47, 정함)**: 검증된 App Link가 아니라 같은 폰의 다른 앱도 이 스킴을 등록할 수 있다. 그래도 두는 까닭: 기본 길은 앱 안 QR 찍기라 스킴을 거치지 않고, 링크로 들어온 짝 맺기도 주소 확인 화면(R-94)과 내 Tailscale 안의 PC인지 확인(#42, R-96), PC 터미널의 허용을 모두 거친다. 다른 앱이 링크를 가로채도 짝 맺기 코드 하나를 얻을 뿐이고, 그 코드는 PC 주인의 Tailscale 계정으로 tailnet 안에서 보내야 하며 PC에서 사람이 허용해야 쓸 수 있다. App Link로 바꾸려면 우리가 가진 도메인과 서버 쪽 파일이 있어야 하는데 서버를 두지 않는다. 스토어 심사나 사용자 의견으로 필요해지면 다시 정한다.

## 25. 연결은 내장 Tailscale 하나뿐 (#57, 2026-11-13, 판 0.3.0)

메인테이너가 정했다: "아직 테스터 없어. 내장만 지원하자. Tailscale 앱과 tailscale serve 기능 지우고 설계 문서, 관련 문서, Readme, 코드, 그림 등 전부 지워줘." 시작은 폰의 Tailscale 앱이 시스템 VPN이라 결제 앱(삼성 월렛)이 막히고, 껐다 켰다 해야 하는 불편이었다. 조사 결과는 이슈 #57의 댓글에 있다.

**무엇이 바뀌나**

| | 전 | 지금 |
| --- | --- | --- |
| 폰 | Tailscale 앱(시스템 VPN)을 깔고 켜 둠 | 앱 안에 Tailscale(`tsnet`). VPN 권한 없음, 다른 앱에 영향 없음, 앱을 쓰는 동안만 연결 |
| PC | Tailscale 설치, `tailscale serve`로 127.0.0.1의 에이전트에 HTTPS를 붙임, 관리 화면에서 HTTPS 켜기 | 에이전트 안에 Tailscale. PC의 주소에는 포트를 열지 않는다(127.0.0.1도) |
| 준비물 | 양쪽에 Tailscale 설치와 로그인 | Tailscale 계정. 양쪽에서 링크로 한 번씩 로그인 |
| 암호화 | Tailscale + 그 위의 HTTPS | Tailscale(두 기기 사이의 WireGuard). 그 안은 평문 HTTP라 인증서가 필요 없고, PC 이름이 공개 인증서 기록에 남지 않는다 |
| 보낸 쪽 확인 | serve가 붙인 머리글(로컬 프로그램이 지어낼 수 있어 토큰과 함께만 믿음) | 에이전트의 기기가 망에 직접 묻는다(WhoIs). 요청에 적힌 것은 쓰지 않는다 |
| PC 주소 확인(#42) | 폰의 네트워크에 이름과 경로를 물어 추정 | 앱의 기기가 망의 기기 목록에서 '내 계정의 기기'인지 본다. 모든 요청에 같은 규칙 |

**정한 것 (1호가 정함, 메인테이너: "나머지는 내장만 지원한다고 생각하고 너의 의견대로")**

1. **기기 둘.** 폰 앱과 PC 에이전트가 각각 사용자의 tailnet에 기기로 들어간다. 이름은 `askorus-<폰 이름>`, `askorus-<PC 이름>`. PC에 Tailscale이 따로 깔려 있어도 상관없고 쓰지도 않는다. 계정은 이미 쓰는 Tailscale 계정이어도 되고 Askorus용으로 따로 둔 계정이어도 된다. 앱과 에이전트만 같은 계정이면 된다. 이미 로그인된 브라우저에서 링크를 열면 그 계정이 먼저 나오므로, 다른 계정을 쓰려면 그 화면의 계정 바꾸기나 시크릿 창을 안내한다(README의 문제 해결).
2. **로그인은 사람이 브라우저에서.** 에이전트는 `askorus-agent login`(setup의 4단계)이 링크와 그 QR을 보여 주고 기다린다. 앱은 짝 맺기 화면의 1단계와 설정 > Tailscale의 버튼이 브라우저를 연다. 앱과 에이전트는 계정 비밀번호를 받지 않는다. 계정이 없으면 Tailscale의 로그인 화면에서 만든다.
3. **로그인하기 전에는 아무 데도 가지 않는다.** 앱은 사용자가 로그인을 누르기 전에는 기기를 켜지 않는다(Tailscale 서버와도 통신하지 않는다). 로그인한 적이 있으면 앱을 열 때 켠다.
4. **에이전트는 내장 기기에서만 듣는다.** PC의 주소에서 듣는 TCP 포트는 없다(Tailscale의 암호화 터널이 쓰는 UDP 소켓 하나는 있고, 터널이 아는 상대의 패킷만 받는다). 포트는 `agent.json`의 `port`(기본 8790)를 그대로 쓰되, 이제 tailnet 안의 포트다. 이 번호는 돌고 있는 에이전트를 가리키는 이름으로도 쓴다(`shutdown`·`status`의 이벤트와 잠금 파일). 에이전트가 도는지는 포트를 두드려 보지 않고 이것으로 안다.
5. **두 가지가 다 맞아야 들어온다(N4).** ① 에이전트의 기기가 본, 주인 계정(기기가 로그인한 계정)의 기기에서 온 요청 ② 짝 맺은 기기의 토큰. ①이 없으면 토큰이 맞아도 403이다. 태그가 붙은 기기나 다른 사람이 공유한 기기는 사람이 아니거나 다른 계정이라 거절한다. 주인 계정을 모를 때(로그인 전)는 아무도 들이지 않는다. API 핸들러를 다른 소켓에 열어도 보낸 쪽이 없어 아무도 못 들어온다.
6. **앱은 내 계정의 기기에만 보낸다.** 규칙은 네이티브 쪽(`tsbridge.Fetch`)에 있어 화면 코드가 잊을 수 없다. 이름은 폰의 DNS가 아니라 tailnet의 기기 목록에서 찾는다. 짝 맺기 전에는 화면이 먼저 물어(`ownDevice`) 까닭을 말해 준다.
7. **짝 맺기 링크는 v=2.** host가 에이전트 기기의 이름이다. 옛 에이전트의 v=1 링크는 시도하지 않고 "에이전트를 새 판으로 올리세요"라고 한다. 옛 앱은 v=2를 모르는 링크로 거절한다.
8. **진단 로그 끔.** Tailscale 라이브러리가 Tailscale로 보내는 진단 로그를 양쪽 모두 끈다. 기기 키는 폰에서는 앱 폴더(`files/tailnet`), PC에서는 에이전트 설정 폴더(`tailnet`)에 있다.
9. **키 만료.** Tailscale의 기기 키는 기본 180일 뒤 만료된다. `check`가 14일 전부터 알리고, 만료되면 `login`으로 다시 로그인한다. 앱은 '로그인 필요'로 보이고 같은 버튼으로 다시 한다. 관리 화면에서 기기의 키 만료를 끌 수 있다.
10. **지운 것.** 127.0.0.1 리스너, `internal/tailnet`(tailscale CLI), setup·check의 serve와 HTTPS 단계, Funnel 감시와 머리글 검사(R-104), 시험 페이지와 `-test-page`, `serveHosts`·`tailscaleOwner` 설정, 앱의 Tailscale 앱 안내와 스토어 링크, `modules/tailnet-check`와 경로 확인(#42의 구현), 502를 '에이전트 꺼짐'으로 읽던 것.
11. **테스트는 Tailscale에 가지 않는다.** 에이전트의 설치·켜기·끄기 테스트는 `ASKORUS_TEST_NO_TAILNET=1`로 기기 없이 돈다(아무것도 열지 않고 아무도 들이지 않는다). 앱의 테스트는 모듈 대역을 쓴다. 실제 연결은 실제 폰에서 본다(`docs/testing.md`).
12. **iOS는 따로.** Tailscale의 iOS용 라이브러리로 같은 다리를 만들 수 있는지는 iOS를 할 때 본다(C 단계).
13. **Tailscale 라이브러리에서 뺀 것(11-13 보안 검토, 찾음: 2호, 확인: 1호).** 에이전트와 앱의 다리는 빌드 태그 `ts_omit_peerapiserver,ts_omit_c2n,ts_omit_logtail`로만 빌드한다(`tsnode.BuildTags`). 라이브러리가 기본으로 넣는 것 셋을 뺀다: ① 다른 기기를 위한 서비스(PeerAPI: 파일 받기, 디버그 화면). 내장 방식에서는 이것이 PC의 모든 주소에 TCP 포트를 하나 열어, '포트를 열지 않는다'는 규칙과 어긋났다. ② Tailscale의 서버가 기기에 물을 수 있는 진단(C2N). ③ 로그를 올리는 부분과 그 버퍼 파일(올리기는 이미 꺼 두었지만 버퍼 파일에 로그인 링크가 남았다). 태그 없이 빌드한 실행 파일은 Tailscale 기기를 켜지 않는다(`ErrBuildTags`). 빌드하는 곳(배포·테스트 스크립트, CI, 다리 빌드, README)이 모두 같은 태그를 쓰는지 테스트가 본다.
14. **앱은 확인한 주소로만, 터널로만 접속한다(같은 검토).** `tsbridge.Fetch`는 이름이 아니라 방금 '내 계정의 기기'로 확인한 그 기기의 Tailscale 주소로 접속하고, 접속은 내장 기기의 네트워크 스택으로만 한다(`dialTailnet`). 라이브러리의 보통 접속은 tailnet에 없는 이름을 폰의 DNS로 풀고 tailnet 기기가 아닌 주소에는 폰의 네트워크로 나가므로, 확인과 접속 사이에 기기 목록이 바뀌면 토큰이 터널 밖으로 평문으로 나갈 수 있었다.
15. **백그라운드 실행의 콘솔에는 링크를 쓰지 않는다(같은 검토).** `start`로 켠 에이전트의 콘솔은 파일(`background.out`)이라 로그인 링크, 계정, 기기 이름을 적지 않는다(누가 그 로그를 받아 링크를 열면 이 PC를 자기 tailnet에 붙일 수 있다). 링크는 `login`과 `setup`이 사람에게 직접 보인다. `check`·`status`·`start`는 `askorus-agent login`을 안내한다. 기기 상태를 몇 번 잇달아 읽지 못하면 주인 계정을 비워 아무도 들이지 않는다.
16. **Tailscale을 처음 보는 사람에게 설명한다(11-13 밤, 메인테이너 의견).** 로그인을 묻는 자리(앱의 로그인 카드, `login`과 `setup`이 링크를 보이기 전)에서 왜 쓰는지를 한두 줄로 바로 말하고, 앱은 글자 링크 'Tailscale이 뭔가요?'로 설명 시트를 연다(빨간 느낌표는 이 앱에서 오류와 경고라 쓰지 않는다). 설명은 다섯 가지다: 무엇인가, 왜 필요한가, 무엇이 지켜지나, Tailscale이 아는 것(계정, 기기 이름, 접속한 주소와 시간. 질문과 답은 모른다), 비밀번호는 Tailscale의 화면에만. '안전하다'고 보장하는 말은 쓰지 않고 무엇을 하는지만 적는다. 같은 글이 설정 > Tailscale과 README에 있다. 짝 맺기 화면 맨 아래에 있던 안내 줄은 없앴다.
17. **계정 바꾸기는 로그아웃 뒤 로그인이다(같은 날).** 따로 버튼을 만들지 않고, 계정을 잘못 골랐다는 것을 알게 되는 자리에 '로그아웃 / 계정 바꾸기'를 둔다: 짝 맺기 화면의 계정 줄, '이 PC는 내 Tailscale 계정에 없습니다' 상자, 설정 > Tailscale. 확인 글이 두 가지를 미리 알린다: 계정을 바꾸면 PC와 다시 짝 맺어야 하고, 브라우저가 전 계정을 먼저 내놓는다. 에이전트는 `login`이 이미 로그인된 PC에서 `logout` 뒤 `login`을 알려 주고, `logout`은 다시 로그인하는 명령을 알려 준다.

**흐름**

- PC: `setup` → 1 이 PC → 2 AI 프로그램 → 3 에이전트 켜기(자동 시작) → 4 Tailscale 로그인(링크와 QR, 기다림) → 5 폰과 짝 맺기.
- 폰: 짝 맺기 화면 → 1 Tailscale 로그인(브라우저, 돌아오면 앱이 알아챔) → 2 목록에서 PC 누르기 → 이 PC가 맞나요 → 폰에 두 자리 숫자 → PC 화면의 창, 열어 둔 `pair` 창, 짝 맺은 폰 중 하나가 허락 → 짝을 맺었습니다(26절, #58. 그전에는 2 PC에서 `askorus-agent pair` → 3 QR 찍기였고, QR과 링크는 예비로 남았다).
- 돌고 있는 에이전트와 다른 명령(`pair`·`login`·`status`·`check`·`setup`)은 별개 프로세스라 파일로 주고받는다: 기기 상태는 `tailnet.json`, 로그인 링크 요청과 로그아웃 요청은 `tailnet-request`.

**비용과 남은 것**

- 크기: 에이전트 12.6MB → 약 24MB(배포판 기준). 앱은 라이브러리가 약 21MB라 APK 파일이 37MB → 52MB(arm64, 압축하지 않고 담긴다), 스토어에서 내려받는 크기로는 약 +8MB.
- Tailscale 안에서 panic이 나면 프로세스 전체가 죽는다. Android에는 Go가 아는 홈·캐시 폴더가 없어 로그 폴더를 정해 주고(`TS_LOGS_DIR`), 앱이 인터페이스 목록을 읽을 수 없어 가짜 목록을 넣는다(`tsbridge/madeup.go`). Tailscale 판을 올릴 때 실제 폰에서 다시 확인한다.
- Expo Go에는 네이티브 모듈이 없어 PC에 연결할 수 없다. 화면만 볼 때 말고는 빌드한 앱으로 본다. E2E(`scripts/e2e.ps1`)는 Expo Go 기준이라 다시 짜야 한다(따로 이슈).
- EAS 클라우드 빌드는 빌드 전 단계에서 gomobile을 돌리게 해야 한다(`docs/android-release.md` 1.1).
- Play의 데이터 보안 양식을 다시 답한다(내장 Tailscale이 기기 이름과 IP를 Tailscale에 보낸다).
- 아직 안 본 것: 모바일 데이터에서의 연결, 실제 Mac과 Linux에서의 에이전트 로그인, Windows 방화벽 알림.

## 26. 짝 맺기: QR 없이 폰에서 PC를 고르고, 허락은 PC의 창이나 짝 맺은 폰으로 (#58, 2026-11-14)

메인테이너의 물음: "내장tailscale을 쓰는데 여전히 QR인증으로 짝맺기를 해야해? 로그인을 직접 2개 디바이스에 한거니 폰에서 보이는 pc를 선택하고 PC입력(y)없이 짝을 맺어도 되지 않을까?", "터미널 인터페이스를 고집할 필요가 없을거 같아." 검토한 뒤 아래로 정했다.

**무엇이 남고 무엇이 없어지나**

| | 하던 일 | 지금 |
| --- | --- | --- |
| QR | 폰에게 PC의 주소를 알림 | 필요 없다. 앱의 Tailscale 기기가 계정의 기기 목록에서 `askorus-`로 시작하는 내 기기를 찾고, 그 기기에 `GET /v1/hello`로 물어 이름을 받는다. QR과 링크는 목록에 안 보이는 PC(다른 포트)를 위한 예비 수단으로 남는다 |
| 코드(128비트) | 요청한 폰이 PC 화면을 본 그 폰인지 확인 | 목록에서 고를 때는 없다. 대신 폰이 두 자리 숫자를 보여 주고, PC가 묻거나 알리는 곳마다 같은 숫자를 보인다 |
| PC의 `y` | 사람이 이 폰을 받겠다고 확인 | 남긴다. 방법만 바꾼다(아래 셋) |
| 기기 토큰 | 요청마다 확인하는 두 번째 것 | 그대로다. 보낸 쪽을 확인하는 코드에 버그가 있어도 막는다(N4) |

**PC의 허락은 셋 중 하나**

1. **짝 맺기 창이 열려 있다**(터미널에서 `pair`나 `setup`의 마지막 단계가 기다리는 중, 5분): 코드 없는 요청 한 대를 묻지 않고 받는다. 사람이 그 화면을 보고 있다는 것이 허락이다. 받으면 창을 닫고 누가 들어왔는지 이름과 숫자로 알린다. 폰이 먼저 요청하고 기다리는 동안 창을 열어도 들어간다. 창은 그 명령이 도는 동안만 열린 것으로 친다: 명령이 1초마다 살아 있다는 표시를 남기고, 에이전트는 5초 안의 표시가 있을 때만 받는다. 터미널을 닫거나 명령을 강제로 끝내면 창도 닫힌다(R-109). 창 하나는 요청 하나만 받고, 쓴 창은 에이전트가 기억해(다시 켜도 남게 파일에도 적는다) 창 파일이 남아도 다시 쓰지 않는다(R-110).
2. **창이 없다**: 뒤에서 도는 에이전트가 PC 화면에 작은 창으로 묻는다(`internal/dialog`). 폰 이름, 숫자, Tailscale 계정, 주소를 보이고, 기본 버튼은 거절이다. Windows는 에이전트가 자신을 자식으로 띄워 메시지 상자를 보이고, macOS는 `osascript`, Linux는 `zenity`나 `kdialog`가 있고 화면이 있을 때만 된다. 답이 다른 데서 오면 자식을 끝내 창을 닫는다.
3. **PC 앞에 없다**: 이미 짝 맺은 폰이 답한다. 앱이 열려 있는 동안 5초마다 현재 PC에 기다리는 요청이 있는지 묻고(`GET /v1/pair/requests`. 2026-11-25부터 앞 조회가 끝나기 전에는 다음 조회를 보내지 않고, 실패가 이어지면 n번째 실패 뒤 2^n−1번을 건너뛰어 많아야 1분에 한 번, #75), 있으면 이름과 숫자를 보여 허용이나 거절을 받는다(`POST /v1/pair/requests/answer`). 다른 데서 먼저 답이 나면 폰의 물음은 스스로 닫힌다. 자기가 보낸 요청은 자기에게 묻지 않는다(R-114).

셋 가운데 먼저 온 답이 이기고, 한 번 정해지면 바뀌지 않는다(먼저 거절했으면 바로 뒤에 열린 창도 그 요청을 받지 않는다. 늦게 온 답은 오류다, R-112). 2분 안에 아무도 답하지 않으면 끝난다. 창도 없고, 화면에 물을 수도 없고, 짝 맺은 폰도 없으면 바로 '`askorus-agent pair`를 실행하세요'로 답한다.

**쓰지 않기로 한 것**

- **로그인 뒤 몇 분 동안 자동으로 받기.** 눈에 안 보이는 창이고, Tailscale 로그인을 다시 할 때(기본 180일)마다 열린다. 설치한 날 폰을 맺지 않으면 왜 안 되는지도 알 수 없다.
- **내 계정의 기기는 언제나 묻지 않고 받기.** 보안이 Tailscale 계정 하나에만 걸린다. 남이 보낸 로그인 링크를 승인하면 그 사람의 기기가 내 계정에 붙는데, 그 기기가 세션의 최근 대화를 읽고 세션을 멈추거나 지울 수 있게 된다.
- **토큰을 없애고 Tailscale 기기를 허용 목록에 넣기.** 더 단순하지만 확인이 하나로 줄어든다.

**그 밖에**

- 요청을 받는 쪽은 여전히 주인 계정의 기기만이다(`checkCaller`). `hello`도 같다. 토큰은 필요 없지만 그 PC가 계정의 기기 목록에 이미 보이는 것 이상을 알려 주지 않는다(PC 이름, 운영체제, 판, 창이 열렸는지).
- 요청하는 폰이 가진 id(토큰을 받아 가는 것)와 허락하는 폰이 보는 id는 다르다. 허락하는 폰은 토큰을 받아 갈 수 없다.
- 거절당하거나 답을 못 받은 요청은 그 요청이 끝날 때 실패로 센다(요청한 기기가 결과를 묻지 않아도 센다). 한 기기가 10분에 3번, 모두 합쳐 10번이면 10분 동안 묻지 않는다(429 `pair_ask_limit`). 같은 기기가 PC 화면과 짝 맺은 폰을 물음으로 채우거나 요청 자리를 계속 차지하지 못하게 하는 것이다. 짝 맺기 창이 열려 있으면 이 한도와 상관없이 받는다(R-111).
- 감수한 것: 창이 열려 있는 동안에는 같은 계정의 다른 기기가 먼저 요청하면 그 기기가 들어온다. 그래서 `pair`가 들어온 기기의 이름과 숫자를 보여 주고, 내 폰이 아니면 끊는 명령을 같이 알린다. 폰도 코드 없이 맺은 뒤에는 '확인'을 누를 때까지 자기 숫자를 보여 준다(창은 요청을 바로 받아서, 기다리는 화면의 숫자는 볼 틈이 없다. 11-14 실제 폰에서 찾음). 두 자리 숫자는 사람이 알아보라고 있는 것이고 비밀값이 아니다.
- KDE의 `kdialog`에는 글을 꾸밈 없이 보이게 하는 옵션이 없어, 꾸밈에 쓰이는 글자 셋(`<`, `>`, `&`)을 비슷한 글자로 바꿔 넘긴다. 기기 이름으로 물음을 가리거나 꾸밀 수 없다.
- QR로 맺을 때(코드가 있을 때)는 전처럼 터미널에서 `y`로 답한다. 예비 수단이라 바꾸지 않았다.
- 에이전트가 이 기능을 하는지는 `/v1/info`의 `pairing.approve`로 안다. 없으면 앱은 기다리는 요청을 묻지 않는다.
- 작업표시줄 아이콘(상태, 메뉴, 터미널 없는 설치)은 #59에서 따로 한다(29절). 아이콘에는 '폰 추가'를 두지 않고, PC의 허락은 위 셋 그대로다(2026-12-07).
- 아직 안 본 것: macOS와 Linux의 창(실제 기기에서, #52).

## 27. 에이전트 업데이트: 0.4.0은 옛 판 안내, 다음 판에 업데이트 본체와 폰 버튼 (#35, 2026-11-18)

**정한 것(사용자, 11-18)**: 0.4.0(#14)에는 '에이전트가 옛 판' 안내를 넣는다. 그다음 판에 업데이트 본체와 폰의 업데이트 버튼(#35, 2안)을 넣고, #59 작업표시줄 아이콘의 [업데이트]도 같은 본체를 쓴다. 11-09의 '첫 출시는 안내만, 원격 업데이트는 나중에'와 11-16 #59 초안의 '폰에는 업데이트 단추를 두지 않는다'를 이렇게 바꾼다. AI CLI 설치와 로그인은 그대로 PC에서만 한다(#59 정한 것 3).

**왜 이 순서인가**

- 테스터 PC의 0.3.x 에이전트에는 업데이트 코드가 없다. 폰 버튼이든 아이콘이든 0.3.x에서 다음 판으로는 손으로 올린다(설치 한 줄을 다시 실행). 업데이트 코드가 든 판이 깔린 다음부터 손이 들지 않는다.
- 그래서 #14를 #35 때문에 기다리게 하지 않는다. PC 테스터가 적어, 손으로 한 번 더 올리는 비용이 작다.
- 폰 버튼을 아이콘보다 먼저 다는 이유: 테스터는 PC 밖에서 폰으로 쓰는데 앱은 스토어가 먼저 올린다. macOS와 Linux도 같이 된다(#59 아이콘은 Windows 먼저).

**0.4.0: 옛 판 안내(앱만)**

- (2026-12-23부터 `/v1/info`에 `update`가 없는 0.5.0 전 에이전트에만 쓴다. 그 뒤의 에이전트는 아래 '안내를 띄우는 기준'을 따른다.) 에이전트 판(`/v1/info`의 `version`)이 앱 판(`app.json`의 `version`)보다 낮으면 묻기 첫 화면과 내 PC에 안내 카드를 보이고, 연결 진단의 에이전트 줄 아래에 메모 줄을 더한다. 판은 앞의 세 숫자만 비교한다(`0.4.0-dev+…`는 0.4.0). 판을 모르면(손으로 돌린 빌드, 테스트) 보이지 않는다.
- 근거: 업데이트를 모르는 에이전트(0.5.0 전)에는 Releases에 언제나 더 새 버전이 있다. 처음 근거는 '릴리스마다 앱과 에이전트를 같은 판으로 내므로 앱보다 낮은 에이전트에는 새 판이 있다'였는데, 앱과 에이전트를 다른 때에 내면서(`docs/android-release.md` 2절) 맞지 않게 됐다. 폰은 밖에 묻지 않는다(N1 그대로). 0.3.4처럼 GitHub에만 낸 판의 에이전트가 스토어의 앱보다 높을 때는 보이지 않는다.
- 카드: 두 판, [올리는 방법](PC의 운영체제에 맞는 설치 한 줄, 복사, 보내기, 바꾸는 동안 폰이 잠깐 끊긴다는 말), [나중에](이 PC의 두 판에 대해 숨김. 앱이나 에이전트 판이 바뀌면 다시 보임. 폰의 보안 저장소 `agentUpdate.v1`).
- **안내를 띄우는 기준(메인테이너, 2026-12-23, R-264)**: `/v1/info`에 `update`가 있는 에이전트(0.5.0부터)는 `GET /v1/update`의 `newer`가 참일 때만 띠와 카드를 띄우고, 새 버전으로 `latest`를 보인다. 앱 버전과는 비교하지 않는다. 업데이트가 꺼져 있거나 확인에 실패하면 띄우지 않는다(까닭은 설정의 PC 시트가 말한다). 연결 진단의 메모 줄도 같은 기준이고, 확인은 5초까지만 기다린다. 앱이 먼저 업데이트됐을 때 없는 버전으로 업데이트하라고 하지 않고, 그 거짓 안내에 누른 [나중에]가 나중에 나온 진짜 버전을 숨기지 않게 하려는 것이다.
- 기능마다 있던 안내(묻기를 모름, 사진을 붙이려면 올리라는 말)는 그대로 둔다.
- 코드: `app/src/api/agentUpdate.ts`(판 비교, 설치 한 줄, 숨김), `app/src/ui/AgentUpdate.tsx`, `app/src/connections/diagnose.ts`.

**0.5.0: 업데이트 본체와 폰 버튼(#35)** (사용자 11-18 오후: "5번은 기본 켬, 나머지는 추천대로 하자")

- **본체(에이전트, 운영체제 공통)**: 정해진 배포처(우리 GitHub Releases)에서 받기 → 서명 확인 → 진행 중인 작업 기다리기 → 멈추고 바꾸기(직전 판 보관) → 다시 켜기 → 판과 준비 상태 확인 → 실패하면 되돌리기. 터미널의 `askorus-agent update`, 폰 버튼, #59 아이콘의 [업데이트]가 모두 이것을 부른다. Windows, macOS, Linux를 함께 만든다(실제 Mac 확인은 나중).
- **키 둘**: 루트 키는 배포 키를 믿어도 된다고 증명할 때만 쓰고 PC 밖(USB)에 사용자가 정한 비밀번호로 잠가 둔다. 배포 키는 릴리스마다 배포 정보에 서명하고, 이 PC의 `D:\ClaudeHome\askorus-sign\`에 Windows가 이 사용자 계정으로만 풀 수 있게(DPAPI) 잠가 둔다. 그래서 릴리스 때 비밀번호를 넣지 않는다. 에이전트에는 루트 공개키만 들어간다. 배포 키가 새면 루트 키로 순번이 더 높은 새 배포 키를 증명하고, 에이전트는 본 적 있는 순번보다 낮은 증명을 거부한다. 키 만들기와 루트 비밀번호 입력은 사용자가 직접 연 PowerShell 창에서 한다. 테스터는 키를 만들거나 가질 일이 없다.
- **서명 모양**: minisign과 같은 모양이라 `minisign -V`로도 확인할 수 있다. 공개키는 `Ed`·키 id 8바이트·Ed25519 공개키, 서명은 파일의 BLAKE2b-512에 대한 Ed25519(`ED`)와 믿을 수 있는 설명줄에 대한 두 번째 서명.
- **배포 정보**: 릴리스마다 파일 넷을 더한다. `release-key.json`(배포 공개키와 키 순번, 루트가 서명)과 `.minisig`, `release.json`(제품, 판, 낸 때, 만료, 파일마다 OS·CPU·이름·크기·SHA-256, 배포 키가 서명)과 `.minisig`. 판 번호가 배포 순번 역할을 해서 지금보다 낮거나 같은 판은 받지 않는다(옛 판 되돌리기 막기). 만료는 낸 때부터 1년.
- **묻는 때와 곳**: 폰이 물을 때 묻는다(내 PC 화면, 설정의 PC 시트). 에이전트가 6시간 기억한다. 주소는 `https://github.com/heeo-dev/askorus/releases/latest/download/`의 그 파일들이고, 실행 파일은 확인한 판의 `releases/download/v<판>/`에서 받는다. GitHub API는 쓰지 않는다(요청 한도). 넘겨주기는 GitHub의 파일 주소로만 따른다. 크기 한도와 시간 한도를 둔다. 2026-12-07부터 PC에서 사람이 작업표시줄 아이콘의 [업데이트 확인]을 누를 때도 묻는다(#59, 29절. 누르면 새로 묻고, 새로 묻기 1분에 한 번 한도는 그대로이며, 결과는 폰이 물은 것과 같이 6시간 기억한다). 저절로 묻는 타이머는 두지 않는다(11-16 #59 초안의 '하루 한 번'을 메인테이너가 2026-12-07에 뺌).
- **기본 켬(N1)**: 11-09의 '기본 끔'과 '기존 토큰에 자동으로 주지 않음'을 바꾼다. 업데이트 확인과 짝 맺은 폰의 업데이트 버튼이 처음부터 켜져 있다. 서명 확인은 끌 수 없다. 켜져 있다는 것과 끄는 법(`askorus-agent update off`, 폰별 `askorus-agent devices update <id> off`)을 `setup`·`check`의 한 줄과 앱 설정에 보이고, `/v1/info`의 `integrations`에 받는 곳을 적는다. 보내는 것은 IP와 일반 요청 머리글뿐이고, 기기 토큰, 대화, 폴더, PC 이름은 보내지 않는다. 근거: 폰이 시킬 수 있는 것은 '서명이 맞는 공식 최신 판으로 바꾸기' 하나라, 폰을 잃어도 남이 할 수 있는 최악은 공식 판으로 올려 세션을 잠깐 끊는 정도다. 2호 보안 검토에서 이 점을 따로 본다.
- **권한**: 짝 맺은 폰은 처음부터 허용하고, PC에서 폰마다 끌 수 있다. 동시에 하나, 속도 제한, 바꾸기 직전에 그 폰이 끊겼는지 다시 확인한다.
- **진행 중인 작업**: 바꾸기 전에 폰이 끊길 것(답을 기다리는 질문, 열어 둔 폴더의 원격 세션)을 보이고 확인받는다. 바꾸는 동안 새 질문을 받지 않고, 답을 기다리는 질문은 10분까지 기다린다. 열어 둔 폴더 서버는 다시 켜진 뒤 설정대로 돌아온다.
- **바꾸는 대상**: 정해진 설치 위치(`%LOCALAPPDATA%\Programs\Askorus`, `~/.local/bin`)의 릴리스 판만. `-dev` 빌드와 다른 위치는 바꾸지 않고 폰이 설치 한 줄을 보인다. 새 에이전트가 60초 안에 새 판으로 답하지 않으면 직전 판으로 되돌린다. winget으로 깐 것은 건드리지 않는다(아직 winget 배포 없음).
- **폰(N2)**: 0.4.0의 '옛 판' 카드에 [지금 올리기](에이전트가 스스로 바꿀 수 있을 때), 설정의 PC 시트에 '에이전트 0.5.0 · 새 판 0.5.1 [업데이트]'. 진행과 결과는 시트로, 다시 켜진 뒤 앱이 다시 붙는다. 폰은 주소, 경로, 판, 명령, 공개키를 정하지 못하고, 자기가 본 판을 함께 보내 그 사이 판이 바뀌었으면 거절된다. 허용 동작에 '공식 서명 판으로 교체' 하나를 더한다. `/v1/info`에는 필드를 더하기만 한다.
- **서비스에서 나오기와 안 멈추는 옛 에이전트(#70·#71, 2026-11-22, 0.6.3)**:
  - Linux에서 에이전트가 systemd 사용자 유닛으로 돌면 systemd는 에이전트가 끝날 때 유닛에 남은 프로세스를 모두 끝낸다(`Setsid`로는 못 벗어남). 그래서 새 프로그램의 `update-finish`가 '이어받음'을 적기 **전에** `systemd-run --user --scope`로 유닛 밖으로 나온다(pid는 그대로). 나오지 못하면 이어받지 않고, 옛 에이전트가 그대로 돌며 제 파일을 되돌린다(R-177). 새 프로그램이 하는 일이라 이미 깔린 버전도 이 업데이트로 올라온다. macOS의 launchd는 프로세스 그룹만 끝내서 나올 것이 없다.
  - **정한 것(메인테이너, 2026-11-22)**: 멈추라고 한 옛 에이전트가 60초 안에 안 멈추면 '되돌림' 대신 **끝내고 이어받는다**(macOS, Linux). 끝내는 것은 설치 위치의 프로그램(교체 뒤의 `.prev` 포함)으로 도는 `serve`임을 확인한 그 pid 하나뿐이다. Linux는 pidfd로 잡고 확인해서 pid가 다른 프로세스로 넘어가도 신호가 가지 않는다. pidfd가 없는 커널과 macOS는 신호 바로 앞에서 시작 시각을 다시 보는 것까지라 아주 짧은 틈이 남고, macOS의 실행 경로는 프로세스가 켜질 때의 기록이라 그 프로세스 스스로는 바꿀 수 있다. 유닛 안이면 유닛부터 멈추고, 유닛을 못 멈추면 끝내지 않는다. 확인되지 않으면 전처럼 되돌린다. `install.sh`는 `shutdown`이 실패하면 받은 새 프로그램의 숨은 명령 `end-stuck`에 맡긴다. 대상은 그 설정의 포트 잠금 파일에 적힌 pid 하나이고(같은 사용자가 고칠 수 있는 파일이라 실행 파일과 인자를 다시 확인한다), 같은 파일로 도는 다른 설정의 에이전트는 건드리지 않는다(R-178, R-179). Windows는 전처럼 되돌린다.
  - 옛 에이전트가 유닛 안에서 돌았으면 새 에이전트를 켜기 전에 유닛을 멈추고 포트 잠금이 풀릴 때까지 30초까지 기다린다(`Restart=on-failure`가 둘째를 켜지 않게). 그래도 잡혀 있으면 유닛이 되살린 새 프로그램이므로 켜지도 되돌리지도 않고 실패로 적는다(R-182). 유닛 멈춤이 실패해도 잠금이 풀렸으면 켠다. 업데이트로 켜진 에이전트는 다음 로그인까지 유닛 밖에서 돈다(`start`로 켠 것과 같다).
  - `serve`의 멈춤은 25초를 넘으면 로그와 파일 정리에 1초만 더 주고 강제로 끝난다(`shutdown`은 30초를 기다린다). 그때 남은 임시 사진은 다음에 켜질 때 지워진다. 요청받은 멈춤과, 유닛이 켰는데 이미 돌고 있는 경우는 종료 코드 0이다(R-176).
- **API(S4)**: `/v1/info`의 `update`(`on`, `can`, 못 하면 `why`: `off`·`not_release`·`not_installed`·`no_key`, 이 폰의 `allowed`), 켜져 있으면 `integrations`에 `{"id":"update","kind":"update","destination":"github.com/heeo-dev/askorus"}`. `GET /v1/update`는 그것과 `current`·`latest`·`newer`·`checked`·`checkError`(`no_release_info`·`bad_release`·`expired`·`unreachable`·`no_key`)·`running`·`busy`(`asks`, `folders`)·`last`(마지막 업데이트의 `from`·`to`·`state`·`reason`·`at`, state는 `swapped`·`finishing`·`done`·`rolled-back`·`failed`·`not-taken`). `POST /v1/update {"version"}`은 202 `started`, 안 되면 403 `update_not_allowed`, 409 `update_unavailable`·`update_changed`·`update_running`·`update_failed_recently`(켜지지 않아 되돌린 판은 1시간 뒤에), 502 `update_check_failed`. 업데이트 중에는 묻기·비교·다시·종합·토론·새 세션이 503 `updating`(Retry-After 60). 폰별 권한은 `devices.json`의 `noUpdate`(`askorus-agent devices update <id> on|off`).
- **정식 릴리스 빌드의 검사(#48, 2026-11-23)**: `scripts/release.ps1`은 정식 버전(숫자 셋)을 빌드하기 전에 네 가지를 본다. 작업 폴더에 커밋 안 한 변경이 없을 것, `agent/cmd/askorus-agent/main.go`가 그 버전을 적고 있을 것(릴리스 커밋), 커밋이 GitHub에 있을 것, 그 커밋의 에이전트 CI(`agent-unix.yml`, macOS·Linux) 마지막 실행이 통과일 것. 마지막은 id가 가장 큰 실행이고, 그 커밋을 그대로 시험한 push·workflow_dispatch 실행만 센다(pull request 실행은 합친 커밋을 시험한다). 하나라도 아니면 아무것도 빌드하지 않고 서명하지 않는다. 통과하면 작업 폴더가 아니라 그 커밋만 꺼낸 임시 사본(`git clone --shared`)에서 빌드한다(git이 무시하는 파일도 `go:embed roots`로 실행 파일에 들어갈 수 있어서). 사본을 만들 때 사용자 git의 훅과 템플릿은 끄고, 꺼낸 뒤 무시된 파일까지 커밋 밖의 파일이 하나도 없는지 본다. 사본도 git 저장소라 실행 파일에 커밋 정보(`vcs.revision`, `vcs.modified=false`)가 그대로 들어가고, 0.6.3을 이렇게 다시 빌드하면 공개된 파일과 바이트까지 같았다. 건너뛰는 옵션은 없다(`gh` 로그인 필요). 0.5.0~0.6.2가 Mac CI가 실패한 채 나간 것(R-184) 때문이다. 시험 버전은 보지 않는다. 커밋이 아직 main에 없으면 공개 전에 넣으라고 알린다.
- **앱(S5)**: 설정의 PC 시트를 열면 `/v1/info`에 `update`가 있는 에이전트만 '에이전트 업데이트' 칸을 보인다(`ui/UpdatePanel.tsx`: 두 판, 끊길 작업, [지금 업데이트], 진행, 결과). 옛 판 카드(`ui/AgentUpdate.tsx`)는 스스로 올릴 수 있으면 [업데이트](처음에는 [지금 올리기], 2026-11-21 문구 결정으로 바꿈)로 같은 칸을 시트에 열고, 아니면 전처럼 설치 한 줄. 내 PC는 PC에 최신 판을 물어 새 판이 있을 때만 카드를 보인다(2026-12-23부터 앱 버전과 비교하지 않음, 위 '안내를 띄우는 기준'). 처음에는 묻기 화면이 사람이 누르기 전에는 GitHub 확인을 부르지 않았는데, 2026-11-21 사용자 결정(#67, '유저가 놓칠 것 같다')으로 앱을 열면 나오는 묻기 화면도 최신 판을 물어(PC가 GitHub에 묻는 것은 그대로 6시간에 한 번까지), 머리줄(PC가 여럿이면 PC 줄) 바로 아래 한 줄 띠 'PC 에이전트 새 버전 0.5.2 · [업데이트] ×'를 대화 중에도 보인다(`AgentUpdate`의 `variant="band"`). ×는 '나중에'와 같아 그 버전 동안 숨긴다. 업데이트가 끝나면 띠와 카드는 바로 사라지고, 시트를 닫으면 화면이 에이전트 판을 다시 읽으며, 내 PC는 화면에 돌아올 때도 다시 읽는다(#66: 처음에는 끝난 뒤에도 카드가 남았다). 시안: https://claude.ai/artifact/PpDNwEWjkiHYwFEZEqYsk2 진행은 3초마다 `GET /v1/update`를 묻고(`api/selfUpdate.ts`), 바꾸는 동안 답이 없는 것은 기다리며, 판이 새 판이면 끝, 기록이 되돌림·실패·안 받음이면 그 말, 15분이 넘으면 'PC가 아직 안 돌아옴'.
- **보안 검토 반영(2호, 11-18, R-131~R-140)**: 업데이트가 막힌 폰이 허락한 기기는 막힌 채로 들어온다. 기다린 뒤 받기 직전에 켜짐·권한·최신 판을 다시 본다. GitHub에는 새로 묻기 1분에 한 번, 실패는 30분 기억, 본 적 없는 판은 묻지 않고 거절. 새 에이전트는 띄운 pid가 노드에서 듣기 시작해야 켜진 것. 새 프로그램이 '이어받음'을 적어야 옛 에이전트가 끝난다. 폰과 터미널은 `update.lock` 하나를 같이 쓴다. 들어오기와 막기는 한 잠금. 앱의 시간 한도는 GET 30초·POST 75초·따라가기 25분. 키 폴더는 실제 경로로도 본다. 읽을 수 없는 `update.json`은 멈추고, 빌드의 `MinKeySeq`가 바꾼 키를 막는다.
- **개인정보**: 개인정보처리방침에 'PC가 GitHub에 묻는다'를 더한다.
- **테스터가 할 일**: 0.5.0으로 한 번만 손으로 올린다(0.4.x에는 업데이트 코드가 없다). 그다음부터는 앱의 [업데이트]만 누른다.
- **단계**: S1 서명과 배포 정보 → S2 서명 도구(`askorus-sign`)와 `scripts/release.ps1`, 사용자의 키 만들기 → S3 에이전트 본체 → S4 켜기·권한·API·작업 보호 → S5 앱 → S6 문서와 시험, 2호 보안 검토. Windows의 교체 순서, 진행 기록, 시험 목록은 #35 본문이 기준이다.

## 28. 워크트리로 옮겨 간 세션: 작업한 곳 보이기 (#77, 2026-12-01)

**무엇이 문제인가**: Claude Code는 git 저장소에서 `--bg`로 연 세션에 워크트리 규칙을 건다. 고치기 전에 `<저장소>/.claude/worktrees/<이름>`에 작업용 사본과 새 브랜치를 만들어야 해서, 폰으로 일을 시킨 사람은 "고쳤다는데 내 폴더엔 없다"고 헷갈린다. Askorus의 새 세션·멈춘 세션 열기·기록만 세션 열기가 모두 `--bg`라 이 규칙을 받는다. 폴더 열어 두기(서버 모드 `remote-control --spawn same-dir`)의 세션과 한 번에 묻기(`claude -p`)는 받지 않는다(실제 시험으로 확인, 이슈 #77).

**정한 것(사용자, 12-01)**: (가) 앱에 작업한 곳을 보이고, (다)의 안내 한 줄을 그 자리에만 붙인다.

- (나) '원래 폴더에서 고치기' 선택은 뺀다. 에이전트가 `CLAUDE_BG_ISOLATION=none`을 줘도 데몬이 띄우는 세션에 전달되지 않고, 남은 길은 사용자의 `.claude/settings.json`을 고치는 것인데 에이전트는 그 파일을 고치지 않는다.
- (다) 안내 글만 두는 안은 모든 세션에 늘 보이는 일반 설명이 되고, 어느 세션이 옮겨 갔는지 알려 주지 못해 단독으로는 쓰지 않는다.

**만든 것**

- 에이전트(`adapter/claude`): 세션의 폴더(기록의 마지막 `cwd`)가 `<저장소>/.claude/worktrees/<이름>` 아래면 세션 목록에 `worktree {name, branch, originalFolder, originalBranch}`를 더한다(`/v1`은 필드를 더하기만). 이름과 원래 폴더는 경로에서 얻고, 기록의 마지막 `worktree-state` 줄(`worktreeSession`의 `worktreePath`·`worktreeName`·`worktreeBranch`·`originalCwd`·`originalBranch`)이 그 워크트리에 대한 것이면 브랜치와 원래 폴더를 거기서 읽는다. `worktreeSession: null`(워크트리를 나옴) 뒤에는 폴더가 원래 저장소로 돌아오므로 보이지 않는다. 읽기만 하므로 실행기 허용 목록은 그대로다. `worktree-state`는 Claude Code의 내부 기록 형식이라 바뀔 수 있는데, 그 줄이 없거나 모양이 달라도 경로로 이름과 원래 폴더는 보인다.
- 앱(세션 시트): 폴더 칩은 워크트리 이름 대신 원래 폴더 이름을 보인다. '작업한 곳' 칸에 "작업용 사본(워크트리) ○○ · 브랜치 …"와 "원래 폴더 ○○ · 브랜치 …", 그리고 안내 한 줄: "고친 내용은 원래 폴더가 아니라 이 사본에 있습니다. 원래 폴더를 바로 고치려면 '내 PC'의 '폴더 열어 두기'로 그 폴더를 켜고, Claude 앱에서 그 폴더로 새 세션을 만드세요." 옛 에이전트는 이 필드를 보내지 않으니 칸이 없다.
- 워크트리가 지워진 세션(`folder_missing`)은 "이 세션의 작업용 사본(워크트리)이 PC에서 지워져 열 수 없습니다. 원래 폴더는 그대로 있습니다."로 나눠 보인다(안내 한 줄은 숨김).
- 지우기에서 워크트리에 커밋 안 한 변경이 있으면 `session_worktree_dirty`(409)는 0.6.6에서 먼저 넣었다(8절 API, R-192).
- 시험: `adapter/claude` `worktree_test.go`(경로 나누기, 기록 읽기·나옴·다른 워크트리 줄, 긴 이름 자르기), IT-30, 앱 `screens-test`의 세션 시트 두 개. 회귀 R-194.

## 29. PC 에이전트 작업표시줄 아이콘: Windows (#59, 2026-12-07, 버전 0.7.0)

메인테이너의 물음(#59): "PC agent를 Tailscale pc프로그램처럼 작업표시줄에 상주하게 바꾸면 뭔가 더 할 수 있을까?", "터미널 인터페이스를 고집할 필요가 없을거 같아." 11-16에 초안을 쓰고, 11-22에 기술 조사(아이콘, 창, 검은 창)를 끝낸 뒤 미뤘다가, 12-07에 다시 시작해 아래로 정했다.

**목표**: 터미널을 열지 않고 '에이전트 받기 → 설치 → Tailscale 로그인 → AI 로그인 → 폰에서 이 PC 누르기'를 끝내고, 에이전트가 도는지와 로그인 상태를 작업표시줄에서 본다. 터미널 명령(`setup`, `pair`, `check` 등)은 그대로 남고, 아이콘은 같은 일을 화면으로 하는 두 번째 입구다.

**범위**: Windows만. macOS 메뉴 막대(cgo와 Mac 빌드, 공증이 필요)와 Linux 화면은 하지 않고 터미널 방식 그대로 둔다. Microsoft Store·winget, 코드 서명은 따로 정한다.

**정한 것(메인테이너, 2026-12-07)**

| | 정할 것 | 정한 것 |
| --- | --- | --- |
| A | 업데이트를 언제 묻나 | 타이머 없음. 아이콘은 에이전트가 이미 아는 결과(폰이 물은 것, 6시간 기억)를 보이고, PC에서는 사람이 [업데이트 확인]을 누를 때만 묻는다. 27절의 '하루 한 번은 #59 몫'을 뺐다 |
| B | 아이콘의 [업데이트] | 폰 버튼과 같은 길: 끊길 일을 보이고 묻고, 새 질문을 막고, 답을 기다리는 질문은 10분까지 기다린다. 터미널 `update now`(기다리지 않음)는 부르지 않는다 |
| C | 받은 exe를 눌렀는데 이미 설치됨 | 덮어쓰지 않는다. 설치본을 켜거나 도우미를 열고, 받은 파일이 더 새 버전이면 서명된 업데이트로 보낸다. 설치본이 0.5.0보다 옛것이거나 깨졌으면 한 줄 설치를 안내한다 |
| D | 11-16 초안의 폰 `update:{latest,url}` | 뺀다(`/v1/info`의 `update`는 27절이 이미 쓰고, 폰에 업데이트 띠와 버튼이 있다) |
| E | 버전 | 0.7.0 |
| F | 아이콘을 돌리는 곳 | `serve`의 자식 프로세스, 상속한 파이프로만 말한다 |
| G | 업데이트로 온 설치의 바로 가기와 제거 항목 | 설치 위치의 새 버전이 처음 켜질 때 한 번 만든다(버전 표시 파일. 사람이 지운 바로 가기는 다시 만들지 않는다) |
| H | 도우미 창 기술 | Win32 표준 컨트롤과 매니페스트 |
| I | 아이콘의 '폰 추가' | 두지 않는다. 짝 맺기는 지금처럼 폰이 요청할 때 PC에 뜨는 묻는 창(26절의 2)과 터미널 `pair`, 짝 맺은 폰뿐이고 26절의 허락 셋은 바뀌지 않는다 |
| J | 아이콘을 언제 띄우나 | 화면이 있는 세션의 `serve`는 늘 띄운다. `askorus-agent tray off`로 끈다 |
| K | 꺼짐, 켜기와 끄기 | 메뉴의 [끝내기]는 에이전트를 끄고 아이콘도 사라진다. 다시 켜기는 시작 메뉴의 Askorus 바로 가기. 아이콘을 남긴 채 폰 연결만 닫는 '잠시 끄기'는 나중 |
| L | 설치 창에서 고르는 것 | '로그인할 때 켜기'와 '터미널에서 쓰기(PATH)', 둘 다 기본 켬(`install.ps1`과 같은 결과) |
| M | 제거 | '설정 › 앱'의 Askorus 항목이 `askorus-agent uninstall-ui`를 부른다(확인 창, 설정·짝 맺은 폰·Tailscale 로그인까지 지우기는 기본 끔). 실행 파일은 `%TEMP%`로 이름을 바꿔 옮기고 설치 폴더를 지운다. 확인된 설치본만 하고, 잠금·멈춤·옮기기가 실패하면 거기서 멈추며, 제거 항목은 맨 마지막에 지운다. 설정까지 지울 때는 기본 폴더이거나 `agent.json`이 있는 폴더에서 에이전트가 만드는 파일만 지우고(`agent.json`은 맨 마지막, 다른 파일은 남기고 알림), 루트·사용자 폴더·정션·다른 이름의 폴더, 설치 폴더와 서로 담는 폴더는 거절한다. 경로는 실제 경로로 비교한다(#88 리뷰). `agent.json`은 실행 파일을 옮기고 설치 폴더와 제거 항목을 지운 뒤에 지운다(그 전에 멈추면 다시 할 근거로 남음). 질문 사진·만든 사진·agy 사진 폴더의 정리는 그 폴더가 링크·정션이거나 그 너머(Windows는 위 폴더까지)면 아무것도 지우지 않는다(#88 3차 리뷰) |
| N | 도우미의 AI 단계 | 상태(없음 / 로그인 필요 / 준비됨)와 [로그인] 단추(각 AI의 실제 exe를 보이는 새 콘솔 창에서 인자 배열로, 셸 없이). 설치는 공식 설치 페이지 열기와 공식 명령 복사만 하고, 설치 명령을 대신 실행하지 않는다 |
| O | 알림 | 아이콘 풍선(`NIF_INFO`), 같은 일에 한 번 |
| P | 화면 언어 | Windows 표시 언어가 한국어면 한국어, 아니면 영어. 문자열은 한·영 표로 나눈다 |
| Q | 매니페스트와 exe 아이콘 | 스크립트로 `.syso`를 만들고 생성물을 커밋한다(정식 빌드는 커밋만 꺼낸 사본에서 하므로, 27절의 #48) |
| R | Windows CI | 지금 에이전트 CI에 `GOOS=windows` vet·빌드를 더한다. Windows 실행 시험은 PC의 test-all |
| S | 폰 앱 | `/v1/info`에 `desktop: {"tray": true}`를 더하고(더하기만), 앱은 그 PC에 터미널 명령 대신 'PC의 Askorus 아이콘에서 …'를 보인다(같은 0.7.0, 별도 PR). PR-7에서 함: 아이콘 자식이 지금 돌 때만 더하고 아니면 필드가 없다. 앱은 `<key>_tray` 문구를 고르고(AI 로그인·곧 끝남·없는 AI·AI 더하기·묻기의 로그인 실패), 도우미가 로그인을 켜지 않는 Antigravity는 터미널 글 그대로 |
| T | 인터넷 표시(Mark of the Web) | 설치본에 옮기지 않는다(새 파일로 쓴다) |
| U | Windows 11의 `consoleAllocationPolicy=detached` | Windows 11에서 시험한 뒤 넣는다 |

11-16 초안의 정한 것 넷은 이렇게 남는다: ① 내려받은 exe 하나가 스스로 설치(그대로) ② 업데이트는 알림만(#35와 위 A·B로 바뀜) ③ AI CLI 설치와 로그인은 PC에서만(그대로, 설치는 위 N처럼 안내까지) ④ Windows 먼저(이번 일은 Windows만).

**모양**

- 실행 파일은 지금처럼 하나(`askorus-agent-windows-<cpu>.exe`), cgo 없음, 콘솔 앱 그대로다. `-H windowsgui`는 쓰지 않는다(터미널에서 친 답이 셸로 가고 `install.ps1`이 깨진다, 11-22 실측).
- `serve`는 화면이 있는 세션이면(서비스로 켜지지 않음, 세션 0이 아님, 대화형 window station, `ASKORUS_TEST_NO_TAILNET`이 아님, `tray`가 꺼지지 않음) 자기를 숨은 명령 `tray-ui`로 띄운다. #58의 묻는 창(`confirm-dialog`)과 같은 방식이다. 둘은 상속한 표준 입출력 파이프로 JSON 줄을 주고받고, 소켓과 포트는 새로 열지 않는다.
- 파이프가 닫히면(serve가 끝나거나 죽으면) 아이콘도 스스로 끝난다. 아이콘이 죽으면 serve는 로그에 적고 30초 뒤 다시 띄우며, 10분에 3번 넘게 죽으면 그만 띄우고 `check`에 한 줄 남긴다. 11-22 조사에서 아이콘을 serve 안에 두면 아이콘의 버그가 에이전트를 죽였고, 업데이트가 '끝남'을 적은 뒤라 되돌리지도 못했다(재현).
- user32는 아이콘 프로세스만 쓴다(user32를 쓰는 콘솔 프로세스는 로그오프 콘솔 이벤트를 못 받는다). 아이콘 프로세스는 숨은 최상위 창으로 `TaskbarCreated`(탐색기 재시작)와 `WM_ENDSESSION`을 받는다.
- 아이콘은 일을 하지 않고 화면만 맡는다. 일은 serve의 지금 함수가 한다. 아이콘이 직접 하는 것은 기록 폴더 열기, 브라우저로 링크 열기(Tailscale 로그인 주소와 코드에 박은 공식 주소만), 클립보드 복사 셋이다.
- 새 Go 의존성은 없다(`go.mod` 그대로). 알림 영역은 `Shell_NotifyIconW`를 직접, 창은 Win32 표준 컨트롤, 시작 메뉴 바로 가기는 `IShellLinkW`를 `golang.org/x/sys/windows`로 직접 부른다(12-07 시험으로 확인). exe는 약 200KB 커진다.

**파이프 메시지(serve ↔ 아이콘)**

- serve → 아이콘: `state`(언어, Tailscale 상태와 계정, 로그인 링크가 있는지, 키 만료, 짝 맺은 기기 목록, AI별 상태, 업데이트의 현재·최신 버전과 진행, 짝 맺기 요청이 기다리는지, 자동 시작, 처음 설정이 끝났는지), `notify`(풍선 하나, 답을 바라면 ID와 함께), `show-helper`.
- 아이콘 → serve: `revoke <id>`, `tailscale-login`, `tailscale-logout`, `autostart on|off`, `update-check`, `update-start <version>`, `ai-login <agent>`, `ai-read`, `notice-shown <id>`(Windows가 그 풍선을 띄움, 이 답이 와야 기록), `quit`.
- serve는 모든 부탁을 검사한다(모르는 명령, 없는 기기, 아이콘이 본 것과 다른 최신 버전은 거절). 짝 맺기 창을 여는 메시지는 없다(I).

**아이콘 상태**

| 상태 | 그림 | 언제 |
| --- | --- | --- |
| 연결됨 | 기본 로고 | Tailscale 로그인됨, 쓸 수 있는 AI 하나 이상, 짝 맺은 폰 하나 이상 |
| 확인 필요 | 노란 점 | Tailscale 로그인 필요나 키 만료 7일 안, 쓸 수 있는 AI 없음, AI 로그인 만료, 짝 맺기 요청이 PC의 답을 기다림, 짝 맺은 폰 없음 |
| 업데이트 있음 | 파란 점 | 에이전트가 아는 최신 버전이 지금보다 새것(A) |
| 업데이트 중 | 회색 점 | 업데이트 진행 중 |
| 꺼짐 | 아이콘 없음 | 에이전트가 안 돈다(K) |

확인 필요가 업데이트 있음보다 앞선다. 툴팁은 "Askorus · 연결됨 · 폰 2대 · AI 3개"처럼 한 줄. 그림은 16·20·24·32px, 밝은·어두운 작업표시줄용으로 2호가 시안을 낸다.

**메뉴** (이름은 `docs/menu/menu-pc.html`에도 적는다)

| 한국어 | English | 하는 일 |
| --- | --- | --- |
| (상태 줄) | (status line) | 누르면 도우미 창 |
| 설정 도우미 열기 | Open setup | 아래 도우미 창 |
| 짝 맺은 기기 › (기기마다) 연결 끊기 | Paired devices › Disconnect | 묻고 `devices revoke`와 같은 일 |
| Tailscale 로그인 / 로그아웃 | Sign in to / Sign out of Tailscale | 로그인은 링크를 받아 브라우저로 연다(로그인은 사람이 브라우저에서 한다). 로그아웃은 묻고 한다 |
| 업데이트 확인 / 0.x.y로 업데이트 | Check for updates / Update to 0.x.y | A, B. 업데이트가 꺼져 있으면 흐리게 "업데이트 꺼짐" |
| 로그인할 때 켜기 ✓ | Start at sign-in | `autostart on/off`. `ASKORUS_AGENT_DIR`로 띄운 에이전트(시험용 등)의 아이콘은 Run 값을 바꾸지 않고 '바꾸지 못함' 풍선으로 알린다. Run 값은 PC에 설치된 진짜 에이전트의 것이다(2026-12-08 메인테이너 결정, R-204) |
| 기록 폴더 열기 | Open logs folder | 탐색기로 연다 |
| 정보 | About | 버전, 공식 제품이 아니라는 말, 라이선스, GitHub, 문의, 업데이트가 기본으로 켜져 있다는 것과 끄는 법 |
| 끝내기 | Quit | "폰에서 이 PC에 연결할 수 없게 됩니다"를 묻고 에이전트를 끈다(K) |

**설정 도우미 창**: `setup`의 단계를 한 창에 보이는 체크리스트다. 단계마다 ✓ / ! / ○와 단추 하나를 두고, 순서는 권하기만 하고 막지 않는다. 처음 설치 뒤와, 처음 설정이 끝나지 않은 채 켜질 때 저절로 열린다. 창을 닫아도 에이전트는 돈다. 키보드만으로 다 되고, 화면 읽기 프로그램이 읽을 이름을 컨트롤마다 준다.

1. 에이전트: 설치됨, 켜짐, 로그인할 때 켜짐. 관리자 권한 같은 문제는 `setup` 1단계의 말 그대로.
2. Tailscale: [로그인]은 브라우저로 로그인 화면을 연다. 로그인되면 계정과 "폰에서도 같은 계정으로 로그인하세요".
3. AI: Claude Code, Codex, OpenCode, Antigravity 한 줄씩, 상태와 단추(N). 상태는 없음(○) / 로그인 필요·곧 끝남(!) / 준비됨(✓)이고 기준은 `check`와 같다(어댑터의 `Info`). [로그인]은 에이전트가 그 AI의 실제 exe(어댑터가 찾은 것, `.cmd`·셸이 아님)를 어댑터가 정한 인자 배열(`claude auth login`, `codex login`, `opencode auth login`)로, 셸 없이 새 콘솔 창에 띄운다(`CreateProcess`의 `CREATE_NEW_CONSOLE`). 파이프 명령은 `ai-login <agent>`이고, 에이전트는 정해진 이름이고 지금 로그인이 필요한 AI일 때만, AI마다 창 하나만 띄운다. 창이 닫히면 AI 상태를 다시 읽는다. AI 상태를 읽을 때(1분마다, 도우미 창이 열리거나 앞으로 올 때 아이콘이 보내는 `ai-read`, 로그인 창이 닫힌 뒤) 어댑터는 못 찾은 AI 프로그램을 처음과 같은 찾기로 다시 찾고, Windows에서는 설치 프로그램이 바꾼 사용자·시스템 PATH의 새 절대 경로 항목을 먼저 더한다. 원래 PATH 글자는 그대로 두고 새 항목만 뒤에 붙이며(세미콜론이 든 폴더는 인용부호로 감쌈), 레지스트리 값은 `REG_EXPAND_SZ`일 때만 `%변수%`를 펼친다. 질문 처리도 같은 어댑터라 다시 켜지 않아도 설치한 AI를 쓰고, 한 작업은 찾은 프로그램을 한 번만 읽어 실행 파일과 작업 폴더를 같은 값으로 정한다(#89 리뷰, 두 번째 리뷰). Antigravity는 약관 보류(11-25)라 단추 없이 'agy를 한 번 실행해 Google 계정으로 로그인' 안내만 둔다. 없는 AI는 [설치 페이지](공식 페이지를 브라우저로)와, 한 줄 명령이 있는 Claude Code · Codex는 [설치 명령 복사](README의 PowerShell 명령)를 둔다. 페이지와 명령은 아이콘 코드에 고정되어 있고 파이프로는 AI 이름만 오간다. 복사한 뒤 풍선은 명령의 출처(Claude Code: 공식 설치 안내, Codex: OpenAI의 공식 Codex 저장소 안내)와, 인터넷에서 받은 스크립트를 바로 실행한다는 것(Codex는 PowerShell 실행 정책을 우회해)을 말한다. 설치는 실행하지 않는다. 무료 계정을 권하는 안내는 하지 않는다.
4. 폰: Google Play 링크와 "폰의 Askorus 앱에서 이 PC를 누르세요" 안내만. 짝 맺기 칸과 QR은 없다(I). 짝 맺은 폰이 하나 이상이면 ✓.

**짝 맺기**: 바뀌지 않는다. 폰이 코드 없이 요청하면 지금처럼 PC 화면에 묻는 창이 뜨고, 아이콘이 있으면 '확인 필요' 점이 같이 보인다. 짝 맺은 기기 보기와 끊기만 메뉴에 있다.

**터미널 없는 설치**

- 탐색기에서 두 번 누르면 맨 처음 패키지 초기화에서 판정한다: 콘솔에 나 혼자(`GetConsoleProcessList` = 1), 콘솔 창이 있음(`GetConsoleWindow` ≠ 0), 인자가 없거나 `start` 하나, 표준 입출력이 콘솔. 모두 참이면 `CREATE_NO_WINDOW`로 같은 인자로 다시 켜고 끝난다(검은 창 약 0.03초, 11-22 실측). 창 조건이 빠지면 `start`가 자기를 끝없이 다시 켠다(재현). `serve`·`update-finish`·`version`·`confirm-dialog`·`tray-ui`는 다시 켜지 않는다.
- 다시 켜진 뒤 인자가 없으면:

| 상황 | 하는 일 |
| --- | --- |
| 관리자 권한 | 설치하지 않고 "일반 권한으로 다시 누르세요" 창 |
| 설치 위치 밖, 설치 없음 | 설치 창 → 설치 → 설치본 `start` → 설치본이 도우미를 연다. 받은 파일은 지워도 된다고 알린다 |
| 설치 위치 밖, 설치 있음 | C: 덮어쓰지 않는다. 설치본이 돌면 도우미를 열고, 안 돌면 설치본을 켠다. 받은 파일이 더 새 버전이면 그렇다고 알리고 아이콘 메뉴의 [업데이트 확인](서명된 업데이트)을 가리킨다. 설치본이 0.5.0 전이거나 버전을 말하지 않으면 한 줄 설치를 클립보드에 넣고 안내한다 |
| 설치 위치(시작 메뉴 바로 가기), 꺼짐 | `start`. 처음 설정이 끝났으면 풍선 "켜졌습니다", 아니면 도우미 |
| 설치 위치, 켜짐 | 이름 있는 이벤트 `Local\AskorusShowHelper-<port>`로 도우미를 연다 |
| `-dev` 빌드, 정식 표시가 없는 빌드 | 설치하지 않고, 개발용 빌드라 스스로 설치하지 않는다는 창(콘솔이 없어 사용법을 보일 곳이 없다). 정식 표시(`main.official`)는 `scripts/release.ps1`만 넣어, 그냥 `go build`한 파일은 버전이 릴리스 모양이어도 여기에 든다(#88 리뷰) |

- 설치 창: 이 Windows 사용자에게 설치할지, 위치(`%LOCALAPPDATA%\Programs\Askorus`, 바꿀 수 없음), 관리자 권한이 필요 없다는 말, 공식 제품이 아니라는 말, L의 선택 둘, [설치] [취소].
- 설치: 자기 내용을 설치 위치에 새 파일로 쓴다(T) → PATH → 로그인할 때 켜기(`"…exe" start`, 지금 Run 값 그대로) → 시작 메뉴 바로 가기('최소화로 실행')와 제거 항목(G와 같은 코드) → `start`. 순서와 실패 처리는 `install.ps1`과 같게 하고 `update.lock`을 잡는다. `install.ps1`은 바꾸지 않는다. 새 파일은 제 이름의 복사본(`askorus-agent.install-*.exe`)에 쓰고 버전을 확인한 뒤 덮어쓰지 않는 옮기기로 놓는다(업데이트의 `.new`는 쓰지 않음). 설치 위치가 정션·링크 너머면 설치하지 않는다. Run 값·바로 가기·제거 항목이 다른 프로그램의 것이거나 읽지 못하면 그대로 두고 '일부만 됨'으로 알린다(#88 리뷰).
- 설치의 잠금: 같은 설치를 바꾸는 일(스스로 설치, 설치본의 업데이트, 터미널 제거, '설정 › 앱' 제거, `shell-sync`)은 에이전트 폴더와 상관없이 `%LOCALAPPDATA%\Askorus\install-lock`의 잠금 하나를 잡고, 잡은 뒤 설치본을 다시 확인한다. 설치본이 아닌 에이전트(개발용, 두 번째 에이전트)는 지금처럼 자기 폴더의 잠금을 쓴다(#88 리뷰). 0.7.0 전 에이전트는 업데이트할 때 자기 에이전트 폴더의 잠금만 잡아 새 프로그램(update-finish)에 넘기므로, 설치본의 변경은 설치의 잠금과 에이전트 폴더의 잠금을 이 순서로 둘 다 잡는다(어느 하나가 바쁘면 잡은 것을 놓고 바쁨). update-finish는 부모가 설치의 잠금을 쥐지 않았을 때(0.7.0 전 에이전트)만 이어받기를 알리기 전에 그 잠금을 잡고, 잡지 못하면 이어받지 않아 옛 에이전트가 프로그램을 되돌린다. 부모가 둘 다 쥐었으면(0.7.0 이후) 기다리지 않고 바로 이어받기를 알린 뒤, 두 잠금을 넘겨받았는지 확인하고 나서야 시험 기동한다. 넘겨받지 못하면 아무것도 바꾸지 않고 끝난다. 부모는 넘기기가 하나라도 실패하면 끝난 것으로 치지 않고, 새 프로그램이 끝나기를 기다려 준 잠금을 되찾은 뒤 잠금을 다 쥐었을 때만 옛 프로그램을 되돌린다. 아무도 잠금을 다 쥐지 못하면 쓰지 않고 멈추며, 기록은 다음 기동이 정리한다. 기동 때의 기록 정리도 잠금을 쥔 채 한다(#88 5차 리뷰). 같은 폴더를 대소문자·별칭으로 두 번 적어도 잠금은 하나로 센다. 터미널 제거는 바로 가기·표시 파일·제거 항목을 지우지 못하면 거기서 멈추고 설정을 남긴다(#88 4차 리뷰). 에이전트가 켜질 때의 업데이트 기록 정리도 둘 중 하나라도 도는 프로그램이 쥐고 있으면 진행 중으로 본다(#88 3차 리뷰).
- 이미 설치된 파일의 버전은 관리자·개발 빌드 거절 뒤, 그 파일이 정션·링크 없이 닿는 보통 파일이고 Go 빌드 정보가 에이전트 프로그램일 때만 `version`으로 실행해 읽는다. 아니면 깨진 설치로 보고 실행하지 않는다(#88 리뷰).
- 업데이트나 한 줄 설치로 온 설치본(G): serve가 켜질 때 설치 위치의 정식 버전이고 표시 파일(`askorus-shell.txt`)의 버전이 다르면 숨은 명령 `shell-sync`를 따로 띄워 제거 항목을 쓰고, 표시 파일이 없을 때만 바로 가기도 만든다. `shell-sync`는 확인된 설치본에서 설치의 잠금을 잡고 하며, 잠금이 바쁘면 하지 않는다. 업데이트 중이었다면 업데이트가 된 것이 확인된 뒤 update-finish가 잠금을 쥔 채 쓴다. serve는 켜질 때 지난 업데이트의 기록을 먼저 정리하고 그 뒤에 `shell-sync`를 띄운다(먼저 띄우면 `shell-sync`가 쥔 잠금 때문에 기록이 '마무리 중'으로 남았다, #88 6차 리뷰). 새 버전이 켜지지 않아 0.7.0 전 버전으로 되돌렸으면, update-finish가 설치본의 바로 가기·표시 파일·제거 항목을 지운다(그 버전에는 `uninstall-ui`가 없다, #88 3차 리뷰). serve는 셸 DLL(user32를 함께 싣는다)을 싣지 않는다.
- 자동 시작 명령은 `start` 그대로 둔다. 새 명령으로 바꾸면 업데이트가 옛 버전으로 되돌렸을 때 로그인 때 켜지지 않는다.
- SmartScreen: 서명 전까지 '추가 정보 › 실행'을 묻는다. README와 릴리스 글에 안내하고, 보안 기능을 끄라고 하지 않는다.

**업데이트**: 아이콘의 [0.x.y로 업데이트]는 끊길 일(답을 기다리는 질문, 열어 둔 폴더)을 보이고 묻는 창을 거쳐 폰 버튼과 같은 본체를 부른다(B). 업데이트 기록에는 시킨 곳이 '폰 기기' 대신 'pc'로 남는다. 바뀌는 동안 아이콘은 회색 점이고, 옛 serve와 함께 끝난 뒤 새 serve가 새 아이콘을 띄운다. 11-22 조사에서 0.5.0·0.6.2에서 아이콘이 든 버전으로 폰 버튼 업데이트와 되돌리기가 됐다(실제 프로세스, 시험 키).

**알림(O)**: 아이콘 풍선(`NIF_INFO`), 같은 일에 한 번. Tailscale 키 만료 7일 전과 1일 전(키의 만료 시각마다), AI 로그인이 곧 끝남(그 로그인의 끝 시각마다)과 끝남(이 PC에서 로그인되어 있던 AI가 로그인 필요가 될 때. 처음부터 로그인하지 않은 AI는 도우미 창의 몫), 짝 맺기 요청(묻는 창과 같이), 새 버전(버전마다 한 번, 업데이트가 켜져 있고 스스로 업데이트할 수 있는 에이전트만, [업데이트 확인]의 답으로 이미 말했으면 다시 말하지 않음), 업데이트 결과(끝남, 되돌림. 하루가 지난 기록은 말하지 않음). 풍선마다 ID를 붙여 보내고, 아이콘이 Windows에 띄운 뒤(`Shell_NotifyIconW` 성공) `notice-shown`으로 답한 것만 에이전트 폴더의 `tray-told.json`에 남겨 다시 켜도 다시 말하지 않는다. [업데이트 확인]의 새 버전 답도 같은 기록을 쓴다. 기록은 이벤트 키마다 '보내는 중'과 '표시함'을 가지며, 보낼 때는 잠금 아래에서 읽고 '보내는 중'을 예약한 뒤 잠금 밖에서 아이콘의 답을 받는다. 그래서 [업데이트 확인]과 저절로 뜨는 풍선, 같은 폴더를 쓰는 두 에이전트가 같은 풍선을 겹쳐 보내지 않는다. [업데이트 확인]은 사람이 물은 것이라 이미 표시한 버전도 다시 답한다. 넘기지 못했거나, 아이콘이 답하기 전에 끝났거나, 1분 안에 답이 없으면 다음에 다시 말한다. 표시했는데 저장만 실패하면 다시 띄우지 않고 저장만 다시 한다(#89 두 번째·세 번째 리뷰). 짝 맺기 요청은 id의 해시만 두고, 60일 지난 것은 지우며, 키는 500개까지, 256 KiB가 넘거나 깨졌으면 새로 시작한다. 알릴지 정하기 전마다 기록을 다시 읽고, 기록을 바꿀 때는 같은 폴더의 `tray-told.lock`을 OS 파일 잠금으로 잡은 뒤 다시 읽어 바꾼다. 그래서 다른 에이전트(업데이트로 바뀌는 쪽)가 그사이 말한 것은 다시 말하지 않고, 동시에 써도 서로 덮지 않는다(#89 리뷰, 두 번째 리뷰). 아이콘이 없는 동안은 기록하지 않고, 아이콘이 뜨면 말한다. Windows 설정에서 끌 수 있다.

**제거(M)**: 위 표대로. 지금의 `uninstall`이 하는 일(자동 시작, PATH, 고르면 `-all`)에 바로 가기와 제거 항목 지우기를 더한다. 실행 중인 exe도 같은 볼륨 안에서는 이름을 바꿀 수 있다(27절의 교체가 이미 쓴다).

**만들 때 지킬 것(11-22 조사)**

- 아이콘 프로세스는 `HideWindow` 없이 `CREATE_NO_WINDOW`로 띄운다. `HideWindow`는 첫 `ShowWindow`를 먹는다. `startDetached`(`control_windows.go`)에서도 뺀다.
- `serve`에서 `FreeConsole`을 하지 않는다(자식 콘솔 프로그램이 검은 창을 띄운다).
- Win32 포인터는 `//go:uintptrescapes`나 형이 있는 래퍼로 넘긴다. `Shell_NotifyIconGetRect`의 `S_FALSE`도 성공이다. 아이콘은 GUID가 아닌 창과 번호로 등록한다(서명 없는 exe는 GUID가 경로에 묶인다).
- 셸이 없으면 아이콘 추가를 0.5초마다 다시 시도한다.
- 옛 exe로 떠 있는 프로세스가 있으면 `.prev.exe`를 못 지워 다음 업데이트가 막힌다(재현). 교체(`internal/update` `Swap`)가 그때 `.prev.exe`를 다른 이름으로 비켜 놓고 진행하게 한다.

**바뀌는 곳**: `agent/internal/early`(두 번 누름 판정과 다시 켜기, 판정은 순수 함수), `agent/internal/tray`(상태 계산, 메뉴 목록, 파이프 메시지: 모든 OS에서 시험), `agent/internal/tray/win`(Win32), 바로 가기와 제거 항목 패키지, `cmd/askorus-agent`의 `tray*.go`·`selfinstall_windows.go`·숨은 명령 `tray-ui`·`uninstall-ui`와 `tray on|off|status`, `update_phone.go`(시킨 곳), `control_windows.go`, `internal/update/apply.go`, `internal/config`(`tray`), `internal/api`(`desktop.tray`), 리소스(`agent/winres/`, `scripts/make-winres.ps1`, 커밋한 `.syso`), CI. 빌드 태그(`tsnode.BuildTags`)는 그대로다.

**시험**

- 테스트는 Tailscale에 로그인하지 않고, 실제 Run 키·시작 메뉴·제거 항목을 건드리지 않으며(시험용 HKCU 키와 임시 폴더를 주입), 기본으로 화면에 창을 띄우지 않는다. 실제 아이콘을 띄우는 시험은 `ASKORUS_TEST_UI=1`일 때만.
- UT(모든 OS): 상태 표, 메뉴 표(한·영이 모두 있고 긴 줄표가 없음), 파이프 메시지 왕복과 거절, 두 번 누름 판정 표(cmd, PowerShell, Git Bash, 파이프, 파일, 탐색기, 바로 가기, 창 없이 켬), 설치 판정 표, serve의 부탁 처리(가짜 아이콘), `Swap` 비켜 놓기.
- UT(Windows): 바로 가기 쓰고 읽기, 시험용 키에 제거 항목과 자동 시작, 도우미 글이 96·144·192 DPI에서 칸을 넘지 않는지(메모리 DC, 창 없음).
- IT(Windows, test-all): 창 없이 파이프만 말하는 `tray-ui -headless`로 serve와 함께 띄우기·끝나기·다시 띄우기. 11-22 조사의 업데이트 시나리오(0.5.0·0.6.2 → 0.7.x, 켜지지 않는 새 버전의 되돌리기, 아이콘 버그가 에이전트를 죽이지 않음, 옛 exe로 남은 프로세스). 스스로 설치와 제거(`test-install.ps1`처럼 임시 위치). 업데이트 IT는 `releases/latest`에 내기 전에 꼭 돌린다.
- AI 단계(N)를 바꾸는 PR에서는 test-live도 돌린다.
- 사람이 보는 시험: 깨끗한 Windows 계정에서 브라우저로 받아 끝까지(#32와 합침), Windows 11과 기본 터미널이 Windows Terminal일 때, 실제 로그온·로그오프·탐색기 재시작, 125·150% 배율, 내레이터, 숨은 아이콘(^). 11-22 조사 때는 화면 세션이 끊겨 눈으로 본 것이 없으므로, 아이콘이 처음 들어간 뒤 메인테이너가 PC 앞에서 한 번 본다.

**구현 순서(PR 단위, 0.7.0에 함께 낸다)**

| PR | 내용 |
| --- | --- |
| 0 | 이 절, 27절, `CLAUDE.md`, 메뉴 지도, 개인정보처리방침 |
| 1 | 준비(보이는 변화 없음): `startDetached`의 `HideWindow`, `Swap` 비켜 놓기, 업데이트의 시킨 곳, `internal/tray` 모델과 파이프 메시지, CI의 `GOOS=windows` |
| 2 | 리소스: 매니페스트, exe 아이콘, `.syso` 생성 스크립트 |
| 3 | 아이콘: `tray-ui`, serve의 띄우기, 상태, 메뉴(상태 줄, Tailscale, 업데이트, 로그인할 때 켜기, 기록 폴더, 정보, 끝내기), `tray on|off`. 메인테이너가 PC 앞에서 봄 |
| 4 | 도우미 창: 에이전트·Tailscale·폰 단계, 짝 맺은 기기 보기와 끊기, 도우미 열기 이벤트 |
| 5 | 터미널 없는 설치: 두 번 누름 판정, 설치 창, 이미 설치됨, 바로 가기와 제거 항목, `uninstall-ui`, README |
| 6 | AI 단계(N)와 알림(O), test-live |
| 7 | 폰 앱(S), 문서 맞추기, 2호 보안 검토(설치, 제거, 파이프 부탁, 로그인 창, 업데이트), 사람이 보는 시험, 0.7.0 |

**끝난 상태(2026-12-08)**: PR-0~PR-6은 main에 합쳤다(#82 이 절, #83 준비, #84 리소스, #85 아이콘, #86 도우미 창, #88 터미널 없는 설치, #89 AI 단계와 알림). PR-7은 폰 문구(S), 문서 맞추기, 보안 점검의 쉬운 것, 0.7.0 버전 번호다.

- 폰 문구(S): 위 표의 S 줄대로. 옛 에이전트(필드 없음)와 옛 앱(필드를 모름)은 지금처럼 동작한다.
- 보안 점검(main 1d3a950, '배포 전 고칠 것 없음')에서 쉬운 것을 PR-7에 넣었다: 터미널 `uninstall`과 '설정 › 앱' 제거도 관리자 권한이면 거절, 업데이트 실패의 원문(사용자 폴더 경로)은 폰에 보내지 않고 agent.log에만, Codex 줄에 설치 명령이 하는 일을 복사 전에 보임, Claude도 다른 AI처럼 `proc.LookExe`와 `proc.CheckExe`로 찾고 실행마다 확인, 제거가 `%TEMP%`에 남긴 실행 파일은 다음 serve나 설치 때 지움, `update.json`은 `WriteFileDurable`. 0.7.0 뒤에 따로 이슈로 하는 것: 이벤트 DACL, 서명 유효 기간 365일, 원본 exe 핸들 복사, `AllowSetForegroundWindow` 한정, 배포본의 test-tray 경로, `install.ps1`과 `install-lock`의 경합.
- 사람이 보는 UI 시험 `TestRealForm`·`TestRealHelper`·`TestRealIcon`은 한 프로세스에서 같이 돈다(`Run`이 끝날 때 창 클래스를 풂, R-254).
- 사람이 보는 시험은 `docs/testing.md` 5절의 MT-17(깨끗한 Windows 11 계정에서 받기부터 제거까지)이다. 결정 U는 그 결과를 보고 정한다.
- 릴리스는 MT-17 뒤 한 번. `releases/latest`에 내기 전에 업데이트 IT(test-all의 'taskbar icon', 'update from 0.6.x')를 꼭 돌린다.

**아직 안 본 것**(MT-17에서 본다): 눈으로 본 것(검은 창 0.03초가 얼마나 보이는지, 클릭, 창이 앞으로 오는지), Windows 11, 실제 로그온, SmartScreen과 백신의 반응, AI 로그인 명령을 새 콘솔 창에서 띄웠을 때의 모양.
