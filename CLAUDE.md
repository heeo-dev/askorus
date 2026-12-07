# Askorus

여러 AI에게 한 번에 묻고, 답이 같은 곳과 다른 곳을 보여 주는 앱이다. 개발자는 같은 앱으로 자기 PC의 코딩 AI(지금은 Claude Code)를 폰에서 켜고 이어 쓴다.

이 파일은 이 저장소에서 일하는 사람과 AI 코딩 도구(Claude Code 등)가 함께 지키는 규칙이다. Codex 같은 다른 에이전트는 `AGENTS.md`도 본다. 개인 작업 방식과 비밀값의 위치는 git 밖의 `CLAUDE.local.md`와 `.local/`에 둔다.

## 기준 문서

- 설계: `docs/phase1-plan.md`(Phase 1, 내 PC의 Claude 원격), `docs/phase2-plan.md`(Phase 2, 한 번에 묻기).
- 테스트: `docs/testing.md`. 개인정보: `docs/privacy.md`. 브랜드와 문구: `docs/brand/README.md`.
- 메뉴 구조 흐름도(두 입구와 하위 메뉴, 한국어·영어 이름): `docs/menu/menu-pc.html`, `docs/menu/menu-mobile.html`. 메뉴·화면 이름·모드가 바뀌면 설계 문서와 같이 고친다.
- 설계와 다르게 해야 할 일이 생기면 먼저 메인테이너와 정하고, 정해지면 설계 문서를 고친다.

## 정한 것

- 이름은 Askorus(영문 하나, 한국어 표기 애스코러스), 라이선스는 Apache-2.0, 한국과 해외에 같이 낸다. 2026-11-08 Asksemble에서 바꿨다(#31).
- Phase 순서: 1 내 PC의 Claude 원격 → 2 한 번에 묻기 → 3 앱 안에서 보기와 세션 확장 → 4 일 나눠 맡기기.
- AI 연결의 기본은 사용자가 이미 낸 구독과 무료 계정이다. 세 갈래: 내 PC가 대신(핵심, PC의 공식 CLI가 답한다) / 공식 앱으로 넘기기(반자동) / 앱에서 바로(시험).
- 종합 답변은 사회자 AI(그 질문을 받은 AI 중 하나)가 혼자 쓰고, AI끼리 서로의 답을 판정하지 않는다(2026-11-05). 그 밖에 판단이 필요한 곳도 기본은 구독 AI이고, 판정 전용 모델은 옵션이다.
- 우리 서버는 없다. 서버가 드는 기능은 따로 정한다.

## Phase 1 범위

- PC 에이전트: Go 단일 실행 파일. Tailscale을 안에 넣어(`tsnet`) 자기 기기로 망에 들어가고, 그 안에서만 연다(PC의 주소에는 127.0.0.1에도 포트를 열지 않는다, #57). 정해진 `claude` 명령만 실행한다.
- 폰과 PC의 연결은 내장 Tailscale 하나뿐이다(2026-11-13 결정, #57). 폰의 Tailscale 앱(VPN)과 PC의 `tailscale serve`를 쓰는 방식은 지웠다. 양쪽에서 같은 Tailscale 계정으로 한 번씩 로그인한다.
- 폰 앱: React Native + Expo. Android 먼저, iOS는 EAS 클라우드 빌드.
- 1차 출시 요구사항은 F1–F7, F10(폴더 열어 두기, 서버 모드), N1–N10이다. F8–F9는 2차다.
- 확장 원칙 11개를 지킨다: 세션 id `claude:<uuid>`와 `agent` 필드, Claude 코드는 어댑터 하나에만, capability 목록, `/v1`은 필드를 더하기만, `/v1/stream` 자리 예약, 열기 방식 자리, 권한 해제 옵션 금지, 연결 종류, 두 입구, 다국어, 로그인 정보 비접촉.

## 지킬 것

- `claude`는 셸 없이 인자 배열로, 허용된 명령과 인자만 실행한다. 권한을 푸는 옵션은 어떤 AI에도 넘기지 않는다. 묻기에서 웹 도구 두 개(WebSearch·WebFetch)만 두고 그 둘에 거는 허용 규칙은 권한 해제가 아니다(2026-10-30 결정). 묻기의 질문은 인자가 아닌 stdin으로 넘기고, Claude 묻기에는 MCP 서버를 싣지 않는다(`--strict-mcp-config`, claude.ai 커넥터 도구가 들어오는 것을 막음. P2-1).
- Windows에서 AI CLI는 `.cmd`·`.bat`을 거치지 않고 실제 exe로 실행한다(P0-7: 줄바꿈 뒤가 잘리고, cmd.exe가 질문 글을 명령으로 해석할 위험).
- 어떤 AI의 로그인 정보도 읽거나 옮기지 않는다(`~/.claude/.credentials.json`, `~/.codex/auth.json` 등).
- 앱 이름과 로고에 Claude·Anthropic 이름을 쓰지 않고, 공식 제품이 아니라고 적는다.
- 비밀값과 개인 환경 정보(주소, 기기 이름, 사용자 폴더 경로, 메일)는 저장소에 넣지 않는다. `CLAUDE.local.md`와 `.local/`은 git에서 뺀다. 이슈와 PR도 공개되니 같은 기준으로 쓴다.
- 개발자 PC의 Tailscale 설정과 로그인, 실행 중인 Claude 서비스·세션, PC 에이전트는 그 사람의 확인 없이 바꾸거나 끄지 않는다. Tailscale 로그인(에이전트와 앱의 링크)은 그 사람이 직접 한다.
- 요청을 보낸 쪽이 누구인지는 에이전트의 Tailscale 기기가 망에 직접 물어 정한다(`api.WithCaller`). 요청에 적힌 머리글로 정하지 않고, 에이전트의 API를 다른 소켓에 열지 않는다. 앱은 자기 Tailscale 계정의 기기에만 요청을 보낸다(`tsbridge.Fetch`).
- 에이전트와 앱의 Tailscale 부분(`agent`, `tsbridge`)은 정해진 빌드 태그로만 빌드한다(`tsnode.BuildTags`: 라이브러리가 PC 주소에 여는 포트, 서버 진단, 로그 올리기를 뺀다). 스크립트와 README의 명령을 쓰고, 태그를 빼거나 바꾸지 않는다.
- 짝 맺기는 사람의 허락 없이 토큰을 주지 않는다. 허락으로 치는 것은 터미널에 열어 둔 짝 맺기 창, PC 화면에 뜬 창, 이미 짝 맺은 폰 셋뿐이다(#58, `docs/phase1-plan.md` 26절). 시간이 지나면 열리는 창이나 '같은 계정이면 묻지 않고 받기'는 넣지 않는다.
- 에이전트 업데이트(#35, `docs/phase1-plan.md` 27절)는 이 저장소의 GitHub 배포판 중 프로젝트의 키로 서명된 판만, 지금보다 새 판만 설치한다. 서명 확인을 끄거나 건너뛰는 옵션을 넣지 않는다. 폰은 버튼만 누르고 판·주소·경로·명령을 정하지 못한다. 에이전트가 Tailscale 밖으로 묻는 것은 최신 버전을 묻는 것 하나이고, 폰이 물을 때와 PC에서 사람이 작업표시줄 아이콘의 [업데이트 확인]을 누를 때만 묻는다(저절로 묻는 타이머는 두지 않는다, #59, `docs/phase1-plan.md` 29절). 서명 키는 저장소·개발 폴더·CI 밖에 두고, 정식 판은 `scripts/release.ps1 -SignDir`로만 만든다. 배포 키를 바꾸면 `agent/internal/update/roots.go`의 `MinKeySeq`를 올린다.
- 테스트는 Tailscale에 로그인하거나 그 서버와 통신하지 않는다(에이전트는 `ASKORUS_TEST_NO_TAILNET=1`, 앱은 모듈 대역).
- 에이전트와 테스트는 일반 권한으로 돌린다. 관리자 권한 서비스와 충돌한다(구현 전 테스트 6).
- 화면 문자열은 처음부터 한국어와 영어로 나눈다.
- 문구: 긴 줄표(—)를 쓰지 않는다(쉼표나 두 문장으로). 한국어 UI는 '다르다'를 쓴다('갈리다' 아님). 소프트웨어의 버전은 '버전', 새 버전으로 바꾸는 일은 '업데이트'라고 쓴다('판', '올리기' 아님, 2026-11-21). Askorus 뒤 조사는 '가/를/는'이다. 같은 답을 정답의 보장처럼 쓰지 않고, '완전 로컬'처럼 오해를 부르는 말을 쓰지 않는다.

## 테스트

- 기준은 `docs/testing.md`(4단계)다. 고칠 때마다, main에 합치기 전, 배포 전에 `scripts\test-all.ps1`(UT·IT·화면)이 `ALL PASSED`여야 한다. 문서만 고칠 때는 돌리지 않아도 된다.
- 에이전트가 AI CLI를 다루는 부분을 바꾸면 `scripts\test-live.ps1`(실제 AI)도 돌린다. `scripts\e2e.ps1`(에뮬레이터)은 Phase 중간에 한두 번 돌린다.
- 무거운 작업(test-all, test-live, 앱 빌드, `codex exec`, synth-eval)은 PC에서 한 번에 하나만 돌린다. test-all과 test-live는 스스로 기다리고, 나머지는 `scripts\one-at-a-time.ps1`로 돌린다(`docs/testing.md` 2절).
- 기능을 더하면 UT와 시나리오 테스트를 같이 더하고, 버그를 고치면 재현 테스트를 넣고 `docs/testing.md`의 회귀 표에 적는다.
