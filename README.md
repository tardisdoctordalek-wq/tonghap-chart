# 한의원 통합 차트 작성기 (tonghap-chart)

자동차보험(TA) · 건강보험 통합 초진/입원/통원 차트, 도수의뢰, 메모, 날짜표를 한 번에 작성하고 병원 차트(EMR)에 바로 붙여넣을 수 있는 도구입니다.

## 현재 최신 버전
- **v7.8** (`2026.12.04`) — [GitHub Releases](https://github.com/tardisdoctordalek-wq/tonghap-chart/releases/latest)에서 다운로드
  - **Windows 데스크톱 앱 (`261204 통합차트.exe`)**: 별도 설치 없이 단일 `.exe` 실행 (권장)
  - **단일 HTML (`261204 통합차트.html`)**: 웹 브라우저에서 바로 실행 가능

## 주요 기능
- **자동차보험 / 건강보험 통합 차팅**: C/C(NRS·ROM·이학적검사), XR, 물리치료(ICT), 액팅, 첩약/변증, 입원기한(경상/골절 자동 계산), 치료동선 드래그 정렬, 도수의뢰, 메모 자동 생성
- **환자 유형별 날짜표 자동 생성** (`TA.산재.건보 날짜표 8주룰 이후 최종` 기준):
  - 건강보험: `( 건보 / 산재 )`
  - 일반 자보: `26.09.10~ (TA 경상 염좌 12~14급)`
  - 골절 자보: `( TA 골절 )` (입원기한 골절 연동 + 통원 골절 전환 칩)
- **Windows 데스크톱 앱 전용 기능 (`desktop/`)**:
  - Windows 네이티브 **RTF(`CF_RTF`) + HTML + 텍스트** 동시 클립보드 복사로 병원 차트(`RichEdit`)에 엑셀과 동일한 검은 테두리 표 그대로 붙여넣기
  - 상단 **`📌 항상 위`** 창 고정 토글 버튼
  - 병원 로고(`#6D9475`) 기반 앱 아이콘(바탕화면·작업표시줄·창 제목표시줄)
  - 앱 실행 시 GitHub 최신 릴리즈 자동 확인 및 새 `.exe` 원클릭 다운로드 알림 배너

## 저장소 구조
- `YYMMDD 통합차트.html`: 단일 파일 차트 UI 및 차팅/날짜표/RTF 생성 로직
- `desktop/`: Go + WebView2(`jchv/go-webview2`) 기반 Windows 단일 `.exe` 래퍼 및 Win32 클립보드·아이콘 리소스(`desktop/winres/`)
- `.github/workflows/build-windows.yml`: 푸시/PR/릴리즈 시 `windows-latest`에서 `YYMMDD 통합차트.exe` 자동 빌드 및 릴리즈 첨부
- `.github/workflows/release-asset.yml`: 릴리즈 시 `YYMMDD 통합차트.html` 자동 첨부
- `AGENTS.md`: 버전 동기화 규칙, 병원 차트 RTF 규격, 릴리즈 정책 등 AI 에이전트 작업 지침

## 버전 업데이트 및 릴리즈 흐름
1. 최신 `YYMMDD 통합차트.html` 수정 시 파일명·`<title>`·상단 주석·헤더 버전·`#changelogOverlay`·`APP_VERSION` 및 `desktop/winres/winres.json` 버전을 함께 동기화합니다.
2. `main` 머지 후 GitHub Release(`v7.x`)를 게시하면 GitHub Actions가 약 1분 내에 `YYMMDD 통합차트.exe`와 `YYMMDD 통합차트.html`을 자동으로 릴리즈에 첨부합니다.
