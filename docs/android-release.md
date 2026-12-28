# Android 배포 (B2)

2026-10-28 작성, 2026-12-28 고침. **0.7.1(빌드 번호 24)이 2026-12-28에 Google Play 프로덕션에 출시됐다**(https://play.google.com/store/apps/details?id=app.askorus).

PC 에이전트 0.7.1은 2026-12-24에 GitHub 릴리스로 공개했다(태그 `v0.7.1`). 앱 0.7.1의 APK는 프로덕션 출시 뒤 2026-12-28에 같은 릴리스에 더했다. 앱의 첫 프로덕션 출시는 2026-12-23의 0.7.0(빌드 번호 23)이다.

B2 관문은 'Play 내부 테스트 트랙으로 받은 앱을 본인 폰에서 1주일 실제 사용'이다(`phase1-plan.md` 2절, 15절). 이 문서는 빌드 설정과 출시 규칙만 다룬다. 작성자 계정으로 하는 등록과 순서는 작성자의 로컬 메모(`.local/play-console.md`, git에 올리지 않음)에 있다.

## 1. 설정

| 항목 | 값 | 어디 |
| --- | --- | --- |
| 패키지 이름 | `app.askorus` (2026-11-08 이름을 Askorus로 바꾸며 `app.asksemble`에서 바꿈, #31. Play에 처음 올리면 바꿀 수 없다) | `app/app.json` `android.package` |
| Expo 프로젝트 | `@heeodev/askorus`(개인 계정 owner, 2026-11-08 `eas init`으로 만듦, #31). 옛 `@heeodev/asksemble`은 Expo에 그대로 남아 있다. 서명 키는 로컬 빌드와 같은 것(옛 프로젝트에서 EAS가 만든 키, SHA-256 7E:98…)을 같은 날 새 프로젝트의 app.askorus에 올렸다(`.local\eas-upload-key.cmd`, 사용자가 실행). 그래서 클라우드 빌드도 폰의 로컬 빌드 위에 덮어 깔린다 | `app/app.json` `owner`, `extra.eas.projectId` |
| 보이는 버전 | `version` (지금 0.7.1, 2026-12-23) | `app/app.json` |
| 빌드 번호(versionCode) | EAS가 보관하고 store 빌드마다 1씩 올린다. 로컬 빌드는 빌드할 때 번호를 준다(안 주면 1). Play는 앞에 올린 것보다 큰 번호만 받으므로, 로컬에서 만든 AAB를 올린 뒤 EAS로 넘어갈 때는 EAS의 번호를 그 위로 맞춘다. 2026-11-18 기준 0.2.2가 5, 0.3.0이 6, 0.3.1이 7, 0.3.2가 8, 0.3.3이 9, 0.3.4가 10, 0.4.0이 11, 0.5.0이 13, 0.5.1이 14, 0.5.2가 15, 0.5.3이 16, 0.6.0이 17, 0.6.1이 18, 0.6.2가 19, 0.6.5가 20, 0.6.6이 21, 0.6.7이 22다(0.6.3·0.6.4는 에이전트만, 0.7.0은 23, 0.7.1은 24이고 다음은 25부터)(12는 0.5.0을 만들며 시험 폰에 깐 시험 APK가 써서 건너뜀. 0.3.4는 GitHub의 APK만 내고 Play에는 올리지 않았다. 0.4.0은 APK에서 덮어 깔 수 있게 11). Play의 App Bundle 라이브러리에는 2~9가 모두 올라가 있다(2·3·4·6·7은 2026-11-15에 함께 올라갔지만 어느 출시에도 넣지 않음) | `app/eas.json` `cli.appVersionSource: remote` |
| 시험용 빌드 | `preview`: APK, 링크·QR로 폰에 바로 설치 (#57부터 EAS 클라우드 빌드에는 Tailscale 다리가 없어 Gradle이 `checkTsbridge`에서 멈춘다. 지금은 1.1절대로 다리를 만든 뒤 로컬에서 빌드한다) | `npm run build:apk` |
| 스토어 빌드 | `production`: AAB, Play 내부 테스트에 초안으로 올림 (#57부터 EAS 클라우드 빌드에는 Tailscale 다리가 없어 Gradle이 `checkTsbridge`에서 멈춘다. 지금은 1.1절대로 다리를 만든 뒤 로컬에서 빌드한다) | `npm run build:aab`, `npm run eas -- submit -p android` |
| 서명 키 | EAS가 처음 빌드 때 만들고 보관한다. Play에는 업로드 키로 쓰이고, Play가 배포용 키로 다시 서명한다 | EAS 계정 |
| 권한 | 카메라(QR, 그리고 #14부터 질문에 붙일 사진 찍기), 인터넷, 네트워크 상태(CameraX가 끌어오는 media3의 일반 권한)뿐이다(네트워크 상태는 앱의 Tailscale 모듈도 쓴다: 폰의 네트워크가 바뀐 것을 내장 기기에 알린다, #57. VPN 권한은 없다). Expo가 기본으로 넣는 저장소·다른 앱 위에 그리기·진동 권한과, 보안 저장소 라이브러리가 넣는 생체 인증 권한 두 개(`USE_BIOMETRIC`, `USE_FINGERPRINT`)는 뺀다(2026-11-11, #32: 앱은 생체 인증으로 잠그는 저장을 쓰지 않는다. 쓰게 되면 먼저 다시 넣는다). 사진 붙이기(#14, 0.4.0)는 새 권한을 더하지 않는다: 고르기는 Android의 사진 선택 화면, 찍기는 카메라 앱에 맡기고(`FileProvider`로 앱 캐시의 파일 하나만 내줌), 그림 저장은 MediaStore(Android 10부터 권한 없이)를 쓴다. 그래서 Expo의 사진 패키지(저장소 권한과 Google Play 서비스 선언이 따라 들어옴) 대신 앱의 모듈 `app/modules/photo-picker`를 쓴다. 빌드한 파일의 권한은 `aapt2 dump badging <apk>`로 확인한다 | `app/app.json` `blockedPermissions` |

EAS CLI는 전역 설치하지 않고 `npx eas-cli@25.3.0`으로 쓴다(`package.json` scripts). 올릴 때는 scripts의 버전 세 곳을 같이 바꾼다.

Expo Go와 다른 점(스토어 빌드에서만 드러남, `src/config-test.ts`가 지킴):

- 다크 모드: `userInterfaceStyle: automatic`은 `expo-system-ui`가 있어야 적용된다. 없으면 늘 밝은 화면이다(R-14).
- 평문 HTTP: 릴리스 빌드는 막는다(Android의 HTTP 스택과 WebView). 앱이 PC로 보내는 요청은 Android의 HTTP 스택이 아니라 앱에 내장한 Tailscale 기기(Go 라이브러리)가 망 안에서 보내고, 망이 두 기기 사이를 암호화한다(#57). 그래서 `usesCleartextTraffic`을 켜지 않으며 바꿀 것이 없다.
- Tailscale: 앱에 내장된다(`app/modules/tailnet`, 아래 1.1). Expo Go에는 이 모듈이 없어 PC에 연결할 수 없다. 화면만 볼 때 말고는 빌드한 앱으로 확인한다.
- 딥 링크: `askorus://pair`는 앱의 scheme으로 등록된다(Expo Go는 `exp://`).

### 1.1 Tailscale 다리 빌드 (#57)

앱의 Tailscale 부분은 Go 라이브러리(`tsbridge/`, Tailscale의 `tsnet`)다. gomobile로 Android 라이브러리를 만들어 앱의 모듈에 넣는다. 만든 파일은 git에 넣지 않으므로, 앱을 빌드하기 전에 만들고 `tsbridge/`나 Tailscale 판이 바뀌면 다시 만든다.

```sh
go install golang.org/x/mobile/cmd/gomobile@latest golang.org/x/mobile/cmd/gobind@latest   # 처음 한 번
export ANDROID_HOME=<Android SDK> ANDROID_NDK_HOME=<그 안의 NDK> JAVA_HOME=<JDK 17>
tsbridge/build-android.sh arm64                 # 시험용 APK (arm64만)
tsbridge/build-android.sh arm64,arm,amd64,386   # 스토어에 올릴 AAB (네 가지 모두)
```

- 스크립트가 빌드 태그 `ts_omit_peerapiserver,ts_omit_c2n,ts_omit_logtail`를 붙인다(Tailscale 라이브러리의 다른 기기용 서비스, 서버 진단, 로그 올리기를 뺀다. `docs/phase1-plan.md` 25절 13). 태그 없이 만든 라이브러리는 앱에서 켜지지 않는다.
- `-trimpath`와 빈 모듈 목록(`-X=runtime.modinfo=`)으로 만든다. gomobile은 저장소 폴더를 전체 경로로 가리키는 자기 go.mod로 빌드하는데, Go가 그 줄을 모듈 목록에 남기기 때문이다. 모듈 목록은 아무도 읽지 않는다(Tailscale은 git 칸만 읽고 gomobile 빌드에는 그 칸이 없다. 앱의 라이선스 목록은 `go list`로 만든다). 만든 라이브러리와 jar에 이 PC의 폴더 경로(Go 모듈 캐시, Go 툴체인, 사용자 폴더, 저장소)가 남아 있으면 앱에 넣지 않고 멈춘다(#61. 0.3.0~0.3.3의 라이브러리에는 사용자 폴더와 저장소 경로가 들어 있었다).
- 나오는 것: `app/modules/tailnet/android/libs/tsbridge.jar`와 `src/main/jniLibs/<abi>/libgojni.so`. 없으면 Gradle이 `checkTsbridge`에서 멈추고 이 명령을 알려 준다.
- 빌드한 ABI와 앱 빌드의 ABI(`-PreactNativeArchitectures`)가 같아야 한다. 라이브러리가 없는 ABI의 폰에서는 앱이 PC에 연결하지 못한다.
- 크기: arm64 하나가 약 21MB다. APK에는 압축하지 않고 담기므로 APK 파일이 그만큼 커진다(11-13 시험 APK: 37MB에서 52MB). 스토어에서 내려받는 크기로는 약 8MB 늘어난다. 16KB 메모리 페이지에 맞춰 링크한다(Android 15, Play 요구).
- EAS 클라우드 빌드에는 Go와 gomobile이 없다. EAS로 빌드하려면 빌드 전 단계(`eas-build-pre-install`)에서 위 명령을 돌리게 해야 한다(아직 안 함. 지금은 로컬 빌드만).
- Tailscale 판을 올릴 때: `tsbridge`와 `agent`의 `go.mod`를 같이 올리고, S10에서 로그인, 짝 맺기, 묻기를 다시 확인한다(Android의 인터페이스 목록과 로그 폴더 대비 코드가 Tailscale 안쪽에 기대고 있다, `tsbridge/madeup.go`).

## 2. Play에 올리기

- **릴리스 순서**(2026-12-23 메인테이너 결정): 앱은 테스트 트랙에 먼저 내고, 정식은 같은 파일의 승격이다. 앱과 에이전트를 같이 낼 때는 에이전트가 먼저다.
  - 앱과 에이전트를 같이 낼 때: ① 호환 시험(MT-18, `docs/testing.md` 5절) → ② 에이전트를 GitHub 릴리스로 → ③ 6시간 넘게 지난 뒤 앱을 내부·비공개 테스트에(PC가 최신 버전 확인을 6시간 기억한다) → ④ 3~7일 뒤 같은 AAB를 프로덕션으로 승격 → ⑤ 새 APK를 GitHub 릴리스에 더하기(아래 'GitHub 릴리스의 APK').
  - 평소: AAB를 내부 테스트와 비공개 테스트에 같이 올린다. 3~7일 문제가 없으면 같은 AAB(같은 versionCode)를 프로덕션으로 승격한다. 새로 빌드하지 않는다.
  - 급한 버그 수정: 내부 테스트에서 확인하고 바로 프로덕션으로 낸다.
  - 버전 번호와 main 브랜치는 하나다. 베타용을 따로 두지 않는다. 테스트에서 문제가 나오면 고쳐서 다음 패치 번호로 낸다.
  - 프로덕션 승격은 메인테이너가 내라고 한 버전만 한다. Play Developer API로 하거나 메인테이너가 Play Console에서 한다.
  - PC 에이전트는 GitHub 릴리스로 나가고 베타 채널이 없어 모두에게 바로 보인다. 그래서 에이전트를 내기 전마다 지금 프로덕션에 있는 앱(보통 한 버전 전)을 새 에이전트에 붙여 보는 손 시험 MT-18(`docs/testing.md` 5절)을 반드시 한다. 기준은 '`/v1`은 필드를 더하기만'(`docs/phase1-plan.md`의 확장 원칙 4)이고, 옛 앱이 보내는 요청의 테스트 일부가 `scripts\test-all.ps1`에 들어 있다(`agent`의 `TestPicturesOnlyWhenThePhoneAsksAndTheAIIsOn` 등). 업데이트하지 않은 PC도 남으므로 새 앱은 앞 버전의 에이전트와도 동작해야 한다.
- **첫 업로드는 직접**: Google Play API가 새 앱의 첫 업로드를 받지 않아서, 첫 AAB는 Play Console 웹에서 올린다(앱 서명은 기본값, Google이 만든 키). 두 번째부터 EAS submit으로 올리려면 Google Cloud 서비스 계정 키를 EAS에 올려 둔다([Expo 문서](https://docs.expo.dev/submit/android/)).
- **오픈소스 라이선스 목록**(#32): 앱의 설정 › 정보 › 오픈소스 라이선스가 보여 주는 목록은 `app/src/licenses/licenses.json`이다. 패키지를 더하거나 올리면 `app`에서 `npm run licenses`로 다시 만든다(안 하면 `licenses-test`가 실패한다). 내장 Tailscale의 Go 모듈도 이 목록에 들어간다(#57): `agent/go.mod`나 `tsbridge/go.mod`가 바뀌면 `npm run go-libs`(Go가 PATH에 있어야 함)를 먼저 돌린다. 이것이 `app/scripts/go-libs.json`과 저장소의 `THIRD-PARTY-GO.md`(에이전트와 앱의 Go 모듈과 라이선스 글 전부)를 다시 쓴다(안 하면 `go-libs-test`가 실패한다). Expo나 React Native를 올리면 안드로이드 라이브러리도 다시 뽑는다: `app/android`에서 `gradlew :app:dependencies --configuration releaseRuntimeClasspath --console=plain > deps.txt` 뒤 `node ../scripts/android-libs.mjs deps.txt <GRADLE_USER_HOME>`, 그리고 `npm run licenses`. APK나 AAB를 배포할 때 이 목록이 앱 안의 저작권 표시다. 저장소의 표시는 `THIRD-PARTY-NOTICES.md`.
- **알림의 패키지가 앱에 들어가는지**(#49, 2026-12-04): Dependabot 알림이 `app/package-lock.json`의 패키지를 가리키면, 폰에 깔리는 JS 묶음에 그 패키지가 있는지 먼저 본다. 묶음에 없는 패키지는 개발 PC에서만 도는 도구(Expo CLI, Metro, jest)에 딸린 것이다. `app`에서 릴리스 빌드와 같은 설정으로 묶음과 소스맵을 만들고(Metro라 무거운 작업으로 친다, `scripts\one-at-a-time.ps1`), `scripts/bundle-packages.mjs`로 소스맵에서 패키지를 뽑는다.

  ```sh
  npx expo export:embed --platform android --dev false --minify true --entry-file node_modules/expo-router/entry.js --bundle-output <폴더>/index.android.bundle --sourcemap-output <폴더>/index.android.bundle.map --assets-dest <폴더>/assets
  node scripts/bundle-packages.mjs <폴더>/index.android.bundle.map            # 묶음의 패키지 전부: 이름, 버전, 파일 수
  node scripts/bundle-packages.mjs <폴더>/index.android.bundle.map glob ws    # 알림의 패키지만. 하나라도 묶음에 있으면 종료 코드 1
  ```

  2026-12-04 main `d617e24`의 묶음은 패키지 53개이고, 알림이 왔던 node-forge·glob·minimatch·deepmerge·cross-spawn·ws·terser는 하나도 없다. `@expo/cli`에서는 모듈 로더 파일 하나(`metro-require/require.js`)만 들어간다. 묶음에 있는 패키지라면 앱의 위험이므로 버전을 올리고 APK를 다시 낸다. 묶음에 없으면 잠금 파일 안에서 올릴 수 있는지 보고(`npm update <패키지>`), 주 버전이 바뀌어 올릴 수 없으면 '감수할 수 있는 위험'으로 닫고 #49처럼 이유를 적는다. Android 라이브러리(Gradle)와 Go 모듈은 이 방법에 들지 않는다: 그 둘은 위 라이선스 목록이 앱에 들어가는 것 전부다.
- **GitHub 릴리스의 APK**(11-11~. 앱 설치의 기본 길은 2026-12-23부터 Google Play이고, APK는 다른 길이다): 배포판마다 main의 커밋에서 빌드한 APK를 `askorus-android-<판>.apk`로 붙이고(`gh release upload`), 고지 파일도 같이 붙인다(아래 '고지 파일'). 올리기 전에 APK 안에 개인 값이 없는지 훑고, 배포 글에 APK의 SHA-256과 빌드한 커밋을 적는다. README '안드로이드 앱 설치'의 '다른 방법: 릴리스의 APK'가 최신 배포판을 가리키므로 새 배포판에 APK가 빠지면 안 된다. **에이전트를 앱보다 먼저 낼 때**(2026-12-23 메인테이너 결정)는 지금 프로덕션인 앱의 APK를 원래 이름 그대로 붙이고 배포 글에 그 버전과 SHA-256을 적는다. 새 APK는 앱을 프로덕션으로 승격한 뒤 더하고(`gh release upload`), 배포 글에 SHA-256과 빌드한 커밋을 더한다. 먼저 붙이면 테스트가 끝나기 전에 모두가 받게 된다. 에이전트의 업데이트와 설치 스크립트는 자기 파일만 이름으로 찾고 `SHA256SUMS.txt`와 `release.json`에는 APK가 없어서, 나중에 더해도 그 파일들은 바뀌지 않는다. 알릴 것 세 가지는 README에 있다(자동 업데이트 없음, Play 앱으로 옮길 때 다시 설치, 파일 확인).
- **정식 릴리스 빌드의 검사**(#48, 2026-11-23): `scripts/release.ps1`은 커밋 안 한 변경이 없고, 에이전트가 그 버전을 적고, GitHub에 있고, 에이전트 CI가 그 커밋에서(push나 workflow_dispatch) 통과한 커밋만, 그 커밋에서 꺼낸 깨끗한 사본으로 빌드한다(`docs/phase1-plan.md` 27절). 그래서 릴리스 커밋을 푸시하고 CI를 돌려(main이 아니면 `gh workflow run agent-unix.yml --ref <브랜치>`) 통과한 뒤에 빌드한다. 끝에 찍는 `gh release create` 줄에는 `--target <그 커밋>`이 들어 있다.
- **고지 파일**(2026-12-23): 릴리스에 붙은 프로그램마다 그것을 빌드한 커밋의 고지가 있어야 한다.
  - `THIRD-PARTY-NOTICES.md`와 `THIRD-PARTY-GO.md`는 언제나 그 릴리스 커밋의 것이다. 새 에이전트와, 같은 커밋에서 빌드한 APK의 고지다.
  - 릴리스와 버전이 다른 APK를 붙이면, 그 APK를 빌드한 커밋의 고지 파일 두 개도 이름에 앱 버전을 넣어 붙인다. 예: `THIRD-PARTY-NOTICES-android-0.7.0.md`, `THIRD-PARTY-GO-android-0.7.0.md`. 내용은 바꾸지 않는다.
  - 새 APK를 나중에 더할 때는 그 APK를 빌드한 커밋의 두 파일을 이미 붙은 것과 견준다. 같으면 더 붙이지 않고, 다르면 그 파일을 위처럼 앱 버전 이름으로 붙인다. 이미 붙은 파일은 덮어쓰거나 지우지 않는다.
- **에이전트만 바뀐 릴리스**(2026-11-22 메인테이너 결정, 0.6.3부터): 앱이 바뀌지 않았으면 APK를 다시 빌드하지 않고 Play에도 올리지 않는다. `app/app.json`의 버전과 빌드 번호는 그대로 두고, 앞 릴리스의 APK를 이름까지 그대로 붙인다(새로 빌드한 것처럼 이름을 바꾸지 않는다). 고지 파일은 위 '고지 파일'대로 붙인다(2026-12-23에 바꿈. 전에는 앞 릴리스의 고지 파일만 붙여서, 에이전트의 Go 모듈이 바뀌면 새 에이전트의 고지가 빠질 수 있었다). 배포 글에 '앱은 바뀌지 않음, APK는 <앞 버전>과 같은 파일'과 그 SHA-256을 적는다. 0.6.3은 0.6.2(빌드 번호 19)의 APK다.
- **빌드한 PC의 경로 검사**(#63, 2026-11-22): 낼 APK와 AAB는 `scripts\check-build-paths.ps1 -File <파일>`로 검사한다. 이 저장소 폴더(워크트리면 그 바깥 저장소도)와 사용자 폴더의 경로가 든 파일을 이름만 보이고 실패하며, 실패하면 내지 않는다. 앱의 C/C++ 코드는 Expo 설정 플러그인 `app/plugins/withSourcePathMap.js`(`-ffile-prefix-map`으로 앱 폴더를 `app`으로)로 컴파일한다. `app/android`를 손으로 유지하면 그 `build.gradle`에 같은 줄이 있는지 본다(prebuild로 새로 만들면 플러그인이 넣는다).
- **빌드 번호**: Play는 이미 올린 번호보다 큰 번호만 받는다. 로컬 빌드로 첫 AAB를 올렸으면 `npm run eas -- build:version:set -p android`로 EAS가 보관하는 번호를 Play에 올린 번호 이상으로 맞춘다.
- **다시 서명**: Play가 배포용 키로 다시 서명하므로, APK로 깐 앱 위에 Play 앱을 덮어 깔 수 없다. APK 앱을 지우고(폰의 기록도 지워짐) 짝 맺기를 다시 한다.
- **트랙의 조건**: 내부 테스트는 심사와 조건이 없다. 2023-11-13 뒤에 만든 개인 개발자 계정은 처음 프로덕션에 내기 전에 비공개 테스트(테스터 12명이 14일 연속 참여)를 거쳐 '프로덕션 신청'을 하고, 심사는 보통 7일 안이다([Google 도움말](https://support.google.com/googleplay/android-developer/answer/14151465)).
- **무료**: 무료로 낸 앱은 나중에 유료로 바꿀 수 없다.

## 3. 스토어에 쓸 것

내부 테스트는 심사가 없어 대부분 나중에 채워도 되지만, 비공개·프로덕션 테스트 전에는 모두 필요하다.

- **개인정보처리방침 URL**: 글의 기준은 `docs/privacy.md`, 웹페이지 원본은 `docs/privacy/index.html`. 공개 주소는 GitHub Pages의 `https://heeo-dev.github.io/askorus/privacy/`다(#40, main의 `/docs`). 시행일은 판을 낼 때마다 그날로 바꾸고(지금 2026-12-24, 0.7.1: PC에서 폰을 끊을 때도 사진을 바로 지움 #87. 그 전은 2026-11-21, 0.5.1: 묻기 단계가 새 모델을 따라감 #64, 단계 밖 모델 #65, 쓸 수 있는 모델 목록 읽기. 같은 날 0.5.2: 앱을 열면 나오는 한 번에 화면도 에이전트 업데이트를 확인함 #67), 문의 연락처는 Play에 공개하는 개발자 이메일과 같은 주소를 쓴다(2026-11-11 적음). 글을 고치면 두 파일을 같이 고치고 시행일도 바꾼다.
- **데이터 보안 양식**(2026-11-14 메인테이너와 정한 답, 0.3.0부터): 개발자가 받는 데이터는 없지만, 앱에 내장한 Tailscale이 사용자가 로그인한 뒤 Tailscale의 서버에 기기 키, 기기 이름, IP 주소를 보낸다(#57). Play의 정의로는 앱에 든 라이브러리가 보내는 것도 앱이 수집한 것이다. 그래서 수집함: 예, 데이터 유형: 기기 또는 기타 ID만(수집 예, 공유 아니요, 일시적 처리 아니요, 필수, 목적 앱 기능), 전송 중 암호화: 예, 삭제 요청 방법: 예(URL은 개인정보처리방침의 '지우기' 항목 `https://heeo-dev.github.io/askorus/privacy/#en-delete`), 계정 만들기: '앱에서 사용자가 계정을 만들도록 허용하지 않음', 앱 밖에서 만든 계정으로 로그인: 예(계정이 생기는 방법은 '기타', 설명은 "Users sign in with their own Tailscale account, which they create on Tailscale's website. Askorus has no accounts of its own, and the developer never receives the account."). 2026-11-15에 이 답으로 냈다. 공유를 아니요로 둔 근거는 '사용자가 직접 시작해 예상하는 전송' 예외다(로그인은 사용자가 설명을 보고 직접 누른다). 질문과 답은 폰과 PC 사이에서 끝까지 암호화되어 적지 않는다(끝까지 암호화된 데이터의 예외). IP 주소는 위치를 추정하지 않으므로 대략적인 위치로 적지 않는다. 폰의 Tailscale 이름은 0.3.2부터 기기 모델로 만든다(사용자가 정한 폰 이름에 사람 이름이 들어갈 수 있어서). 0.3.1까지는 그 이름을 보냈으니 이 답으로는 0.3.2 이상을 올린다. 0.2.x까지의 답은 '수집·공유하지 않음'이었다. 이 답이 사실이려면 앱에 들어가는 라이브러리도 아무것도 보내지 않아야 한다: QR은 앱의 모듈(`app/modules/qr-scanner`, CameraX + ZXing)이 폰 안에서 읽고, Google ML Kit·Play 서비스·Firebase처럼 진단이나 사용 통계를 보내는 라이브러리는 넣지 않는다(2026-11-11, #32, R-97. `licenses-test`가 릴리스 빌드의 라이브러리 목록에서 지킨다). 패키지를 더할 때는 `app/android`에서 의존성 목록을 다시 뽑아(2절의 라이선스 목록과 같은 명령) 새로 들어온 라이브러리를 본다. 짝 맺은 PC 주소와 기기 토큰은 폰의 보안 저장소에만 두고, 통신은 사용자의 Tailscale 망 안에서 사용자의 PC와만 한다. 카메라는 QR 읽기와 질문에 붙일 사진 찍기(#14, 0.4.0)에 쓴다. 붙인 사진은 질문처럼 사용자의 PC로만 가고(끝까지 암호화) 개발자는 받지 않는다. 0.5.0의 남은 사용량과 에이전트 업데이트도 이 답을 바꾸지 않는다(앱은 사용자의 PC에만 닿고, 사용량은 PC의 AI 프로그램이, 새 판은 PC의 에이전트가 GitHub에 묻는다).
- **앱 이름·설명**: 칸마다 넣을 글은 `docs/store/listing-ko.md`·`listing-en.md`. 설명 끝에 '공식 Anthropic·Claude 제품이 아니다'를 적는다.
- **그림**: 아이콘·대표 그림·스크린숏은 `docs/store/README.md`의 체크 목록. Claude·Anthropic 로고나 이름은 쓰지 않는다.
- **콘텐츠 등급·대상 연령·광고 없음**: 설문으로 답한다.
- **앱 액세스(심사자가 앱을 보는 방법)**: 앱 자체의 계정은 없다. PC에 연결하려면 Tailscale 계정으로 로그인한다(#57, 앱이 브라우저의 Tailscale 화면을 연다). 앱은 사용자 자신의 PC가 있어야 동작하므로, PC가 없는 심사자는 첫 화면의 '예시 보기'(See an example, #51)로 질문, 세 AI의 답, 종합 답변, 토론과 답 아래의 공유·신고(#50)를 본다. 안내 칸에는 이 길을 영어로 적는다.
