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
  - `desktop/clipboard_windows.go`: Win32 `user32.dll` / `kernel32.dll` / `shcore.dll` / `shell32.dll` 직접 호출 (`runtime.LockOSThread()`로 클립보드 스레드 안전성 보장)
  - `desktop/embed_html.go`: 빌드 시 최신 `*통합차트.html`을 `desktop/chart.html`로 복사해 `//go:embed` 임베드
  - `desktop/winres/`: 병원 로고 기반 다중 해상도 아이콘(`app.ico`, 브랜드 컬러 `#6D9475` 세이지그린 + 화이트 심볼, `IconId: 1`), `PerMonitorV2` DPI 매니페스트, Windows 파일 속성 메타데이터(`winres.json`). HTML에도 동일 디자인 인라인 SVG 파비콘 포함.
- **`.exe` 중심 GitHub 릴리즈 정책**:
  - 앞으로 배포는 **Windows `.exe` 중심**으로 진행합니다.
  - GitHub 릴리즈(`v8.x`)를 게시하면 `.github/workflows/build-windows.yml`이 `windows-latest`에서 `go-winres` + `go build -ldflags "-H=windowsgui -s -w"`로 `YYMMDD 통합차트.exe`를 자동 빌드해 릴리즈에 첨부합니다. (`.github/workflows/release-asset.yml`이 HTML도 함께 첨부)
  - 앱 실행 시 `checkLatestRelease()`가 `APP_VERSION`과 최신 릴리즈 태그를 비교해 새 버전이 있으면 상단 알림 배너를 표시하며, `.exe` 및 HTML 모두 클릭 시 바로 파일을 다운로드하지 않고 GitHub 릴리즈 페이지로 안내합니다 (`.exe` 모드에서는 기본 브라우저로 릴리즈 페이지 열기).
