# AGENTS.md — 통합차트 프로젝트 작업 규칙

이 저장소의 통합차트 HTML 및 Windows 데스크톱 앱(`.exe`)을 수정할 때는 항상 다음 규칙과 기술 맥락을 따르세요:

## 1. 기본 작업 및 버전 동기화 규칙
1. **최신 파일 기준 작업**: 저장소 루트에 있는 가장 최신 `YYMMDD 통합차트.html` 파일을 기준으로 작업합니다.
2. **버전 및 제목 동기화 필수**: 기능 추가·수정 시 별도 지시가 없어도 오늘 날짜 기준으로 아래 항목을 함께 업데이트합니다.
   - **버전업 단위 규칙 (`v8.0` 기준)**:
     - 마이너한 업데이트(버그 수정, 문구/스타일 조정, 작은 편의 개선 등): **`+0.01`** (예: `8.0` → `8.01` → `8.02`)
     - 큰 업데이트(새 기능·모드 추가, 주요 입력/출력 구조 개편 등): **`+0.1`** (예: `8.0` → `8.1`, `8.02` → `8.1`)
   - 파일명: `YYMMDD 통합차트.html` (날짜가 바뀌면 새 파일명으로 갱신하고 이전 날짜 파일은 `git mv`로 이동하여 히스토리 유지)
   - HTML `<title>YYMMDD 통합차트</title>`
   - 파일 상단 HTML 주석 `<!-- [YYMMDD 업데이트 - v8.x] ... -->`
   - 상단 헤더 `last updated YYYY.MM.DD v8.x`
   - `#changelogOverlay` (`📋 수정내역` 팝업) 최상단에 신규 버전 `(최신)` 추가 및 직전 버전의 `(최신)` 제거 (`var(--text3)`)
   - 스크립트 상수 `APP_VERSION` (`'8.0'`, `'8.01'`, `'8.1'` 등) — GitHub 릴리즈 태그(`v8.x`)와 `compareVersions()` 소수점 단위 비교 기준 버전
   - `desktop/winres/winres.json`의 `file_version` / `product_version` (`8.0` → `8.0.0.0`, `8.01` → `8.0.1.0`, `8.1` → `8.1.0.0`) 및 `FileVersion` / `ProductVersion`도 새 버전으로 동기화
   - `README.md`의 현재 최신 버전·날짜·파일명(`YYMMDD 통합차트.exe` / `YYMMDD 통합차트.html`) 및 추가·변경된 주요 기능도 함께 동기화
3. **아티팩트 카드 제공**: 수정 완료 후에는 사용자가 채팅창에서 바로 미리보기·다운로드할 수 있도록 아티팩트 디렉터리에 `YYMMDD 통합차트.html` (`UserFacing: true`, `RequestFeedback: false`)을 함께 생성합니다.
4. **기존 디자인·코드 규칙 유지**: 단일 HTML 파일 구조, 라이트/다크 모드 CSS 변수(`var(--surface)`, `var(--border)` 등), 기존 복사 함수(`doCopy`) 및 상태 초기화(`setChartMode`) 패턴을 유지합니다. 기존 네이밍/포맷을 임의로 리팩터링하지 않으며, 함수·변수명 변경 시 이유를 설명합니다.
5. **대화 스타일**: 가능하면 간단하게 답변하고, 추측이 아닌 사실에 근거해 설명합니다(확실하지 않으면 확실하지 않다고 명시).

## 2. 병원 차트(EMR) 날짜표 및 RTF 클립보드 규격
- **날짜표 기준 파일**: `TA.산재.건보 날짜표(8주룰이후 최종).xlsb` (메모 하단 `#dateTableCard`에 표시)
  - **건강보험 (`gb`)**: `( 건보 / 산재 )` 3×6 표 (선택적 `수상일` 입력 `#injuryDateGB` 지원)
  - **일반 자동차보험 (`ta-mild`)**: `26.09.10~ (TA 경상 염좌 12~14급)` 9×6 표
  - **골절 자동차보험 (`ta-fx`)**: `( TA 골절 )` 6×6 표 — 입원기한 `골절` 선택 시 자동 연동, 통원 골절 환자용 수동 전환 칩(`경상 (12~14급)` / `TA 골절`) 제공
- **병원 차트(`RichEdit`) 붙여넣기 핵심 제약**:
  - 병원 차트 편집기는 Windows `RichEdit` 기반으로 **`CF_HTML` 표를 무시하고 `CF_RTF`(Rich Text Format)만 표로 인식**합니다.
  - 브라우저(순수 HTML)에서는 보안상 Windows 네이티브 `CF_RTF`를 쓸 수 없으므로, **데스크톱 앱(`.exe`)의 Win32 클립보드 API**를 통해 `CF_RTF` + `CF_HTML` + `CF_UNICODETEXT`를 동시에 기록합니다.
- **엑셀과 일치하는 검증된 RTF 표 규격 (`buildDateTableRtf`)**:
  - 6열 고정폭 `1035 twips` (69px/열, 총 414px — 엑셀 416px과 일치, `1140 twips` 이상이면 차트 우측 경계를 넘어 6열 줄 벌어짐 발생)
  - 행 설정: `\trowd\trautofit0\trgaph35\trleft-35\trrh330` + 각 셀 `\clftsWidth3\clwWidth1035`
  - 글꼴: `Malgun Gothic` (`\f0\fs16`, 8pt, `\ansicpg949`, `\uc1` + `\u<signed16>?` 한글 유니코드 이스케이프)

## 3. Windows 데스크톱 앱(`desktop/`) 구조 및 릴리즈 정책
- **구현 구조** (`CGO_ENABLED=0`, 순수 Go + `github.com/jchv/go-webview2`, 단일 `.exe`, Windows 10/11 추가 런타임 불필요):
  - `desktop/main.go`: 로컬 루프백 서버(`127.0.0.1:47391`, 폴백 `:0`)로 임베드된 HTML 서빙(`localStorage` 영구 유지, `%LOCALAPPDATA%\TonghapChart`), 로컬 API 제공:
    - `POST /api/copy-rtf` (`CF_RTF` + `CF_HTML` + `CF_UNICODETEXT` 동시 기록)
    - `POST /api/copy-text` (`CF_UNICODETEXT`)
    - `POST /api/always-on-top` (`📌 항상 위` 창 고정 토글)
    - `POST /api/open-url` (업데이트 배너 클릭 시 기본 브라우저로 GitHub URL 열기 — `https://github.com/tardisdoctordalek-wq/tonghap-chart/` 도메인만 허용)
    - `GET/POST /api/cc-presets` (`desktop/presets.go`, `%LOCALAPPDATA%\TonghapChart\cc-presets.json`에 C/C 부위별·특이사항·P/H 서식 원자적 파일 저장 및 `.bak` 복구 지원)
    - `GET/POST /api/hiworks/config` (`desktop/hiworks_config.go`, `%LOCALAPPDATA%\TonghapChart\hiworks-config.json`에 하이웍스 방 규칙·전송 옵션 원자적 저장 및 `.bak` 복구, 환자 정보·Plan 본문 미저장)
    - `GET /api/hiworks/windows` (`desktop/hiworks_sender.go`, 열려 있거나 최소화된 창 스캔, `?all=1` 전체 프로그램 표시)
    - `POST /api/hiworks/send` (`desktop/hiworks_sender.go` + `desktop/hiworks_win32_windows.go`, 선택 채팅방 순차 전송 및 전송 중 `📌 항상 위` 임시 해제·복원 연동)
  - `desktop/clipboard_windows.go`: Win32 `user32.dll` / `kernel32.dll` / `shcore.dll` / `shell32.dll` 직접 호출 (`runtime.LockOSThread()`로 클립보드 스레드 안전성 보장)
  - `desktop/hiworks_win32_windows.go`: 순수 Go Win32 `syscall.NewLazyDLL` 기반 창 탐색(`EnumWindows` 콜백 `sync.Once` 1회 등록)·포커스 전환·`SendInput`(64비트 `INPUT` 40바이트 크기 컴파일 타임 검증)·클립보드 읽기(`RtlMoveMemory` 사용)
  - `desktop/embed_html.go`: 빌드 시 최신 `*통합차트.html`을 `desktop/chart.html`로 복사해 `//go:embed` 임베드
  - `desktop/winres/`: 병원 로고 기반 다중 해상도 아이콘(`app.ico`, 브랜드 컬러 `#6D9475` 세이지그린 + 화이트 심볼, `IconId: 1`), `PerMonitorV2` DPI 매니페스트, Windows 파일 속성 메타데이터(`winres.json`). HTML에도 동일 디자인 인라인 SVG 파비콘 포함.
- **`.exe` 중심 GitHub 릴리즈 정책**:
  - 앞으로 배포는 **Windows `.exe` 중심**으로 진행합니다.
  - GitHub 릴리즈(`v8.x`)를 게시하면 `.github/workflows/build-windows.yml`이 `windows-latest`에서 `go-winres` + `go build -ldflags "-H=windowsgui -s -w"`로 `YYMMDD 통합차트.exe`를 자동 빌드해 릴리즈에 첨부합니다. (`.github/workflows/release-asset.yml`이 HTML도 함께 첨부)
  - 사전 테스트 요청 시에는 릴리즈를 만들지 않고 `feat/**` 브랜치 푸시로 `.github/workflows/build-windows.yml`의 Actions 아티팩트(`tonghap-chart-windows-exe`)를 먼저 제공한 뒤, 사용자 확인 후 `main` 머지 및 `v8.x` 릴리즈를 게시합니다.
  - 앱 실행 시 `checkLatestRelease()`가 `APP_VERSION`과 최신 릴리즈 태그를 비교해 새 버전이 있으면 상단 알림 배너를 표시하며, `.exe` 및 HTML 모두 클릭 시 바로 파일을 다운로드하지 않고 GitHub 릴리즈 페이지로 안내합니다 (`.exe` 모드에서는 기본 브라우저로 릴리즈 페이지 열기).
- **로컬 Linux Go 검증 주의사항**:
  - `desktop/go.mod`에는 의도적으로 `go-webview2`를 추가하지 않습니다(CI에서 `go get github.com/jchv/go-webview2@latest && go mod tidy` 수행).
  - 로컬 Linux에서 검증할 때는 최신 `*통합차트.html`을 `desktop/chart.html`로 임시 복사한 뒤 `go test -v ./...` 및 `main.go`를 제외한 `GOOS=windows GOARCH=amd64 go vet` / `go test -c -o /dev/null`로 확인하고 `desktop/chart.html`을 삭제합니다.

## 4. 하이웍스(Hiworks) Plan 다중 전송 규칙 (`v8.3`~)
- **버튼 역할 분리 (확정 UX)**:
  - **`치료플랜 복사` (`copyChart`)**: 항상 **클립보드 복사만** 수행합니다 (복사 시 자동 팝업 옵션은 불필요하여 제거됨).
  - **`💬 하이웍스 전송`**: 데스크톱 앱(`.exe`) 전용 버튼으로, 클릭 시 키워드 매칭 기반 Plan 다중 전송 확인 팝업(`#hiworksPlanOverlay`)을 엽니다.
- **초기 기본값**:
  - 전송 모드: **안전모드(`safety_mode_paste_only: true`, 붙여넣기만 / Enter 직접 입력)** 기본 활성화. 상단 배지(`🛡️ 안전모드` ↔ `⚡ 즉시전송`) 및 팝업 하단에서 원클릭 토글 가능.
  - 기본 채팅방 규칙 3개: `xr방`(`x-ray, xr, 촬영, CT, MRI`), `진료실`(`액팅, 침, 부항, 약침, 추나`), `입퇴원방`(`입원수속, 퇴원예정, 퇴원, 입원기한`). 상단 `💬 하이웍스 설정`(`#hiworksSettingsOverlay`)에서 자유 편집·추가·삭제 가능.
- **오발송 방지 안전장치**:
  - `Ctrl+F` 검색 미사용 — 열려 있거나 최소화된 개별 채팅방 창만 탐색(미확인 카운터 `(N)`/`[N]` 제거 후 정확 일치 → 부분 일치 순, 메인창 제목 제외, 닫힌 방 건너뜀).
  - `Ctrl+V` 직전(1차) · `Enter` 직전(2차) **2중 포커스 검증**(HWND·프로세스명·창 제목 확인, 포커스 탈취 시 즉시 중단), 다중 전송 완료 후 클립보드 원복.
  - 안전모드에서는 붙여넣기 후 하이웍스 창에 포커스를 유지하고, 통합차트 창으로 복귀(`window.focus`) 시 기존 `📌 항상 위` 상태를 재적용합니다.

## 5. 플러그인 활용 규칙
- **HTML UI 검증 (Chrome DevTools)**: `YYMMDD 통합차트.html` 수정 후 로컬 서버로 열어 콘솔 에러 0건을 확인한다. 핵심 동선(자보/건보 전환, CT/MRI 독립 모드, C/C 서식 칩 클릭 및 `Shift+클릭`, 입원기한·날짜표 생성, `↺ 초기화`)과 `.exe` 전용 UI(`#hiworksPlanOverlay` 등)의 브라우저 모드 안전 동작을 점검한다.
- **설계·테스트·디버깅 (Superpowers)**: 새 기능 추가 전 `AGENTS.md`의 버전 동기화·RTF 규격·하이웍스 안전모드 규칙을 반영한 구현 계획부터 수립한다. `desktop/` Go 로직 변경 시 `hiworks_test.go`·`presets_test.go`에 실패 테스트를 먼저 작성(TDD)하고, 버그 발생 시 추측 수정 대신 원인부터 단계적으로 추적한다.

