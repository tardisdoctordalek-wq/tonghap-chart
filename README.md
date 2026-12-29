# 한의원 통합 차트 작성기 (tonghap-chart)

자동차보험(TA) · 건강보험 통합 초진/입원/통원 차트, 영상촬영(CT/MRI) 예약·의뢰서, 도수의뢰, 메모, 날짜표를 한 번에 작성하고 병원 차트(EMR)에 바로 붙여넣을 수 있는 도구입니다.

## 현재 최신 버전
- **v8.3** (`2026.12.29`) — [GitHub Releases](https://github.com/tardisdoctordalek-wq/tonghap-chart/releases/latest)에서 다운로드
  - **Windows 데스크톱 앱 (`261229 통합차트.exe`)**: 별도 설치 없이 단일 `.exe` 실행 (권장)
  - **단일 HTML (`261229 통합차트.html`)**: 웹 브라우저에서 바로 실행 가능

## 주요 기능
- **자동차보험 / 건강보험 통합 차팅**: C/C(NRS·ROM·이학적검사), XR, 물리치료(ICT), 액팅, 첩약/변증, 입원기한(경상/골절 자동 계산), 치료동선 드래그 정렬, 도수의뢰, 메모 자동 생성, `↺ 초기화` 지원
- **영상촬영(CT / MRI) 독립 모드**: 재진환자 포함 외부 영상촬영 예약 서식 및 진료의뢰서 문구 자동 생성 (대경영상의학과 / SM영상의학과, 부위별 영문·좌우 표기, MRI 1부위 / CT 최대 2부위 제한)
- **C/C 부위별 · 특이사항 · P/H 서식 저장 및 파일 영구 보존**:
  - 각 입력칸 상단 서식 칩 클릭으로 즉시 적용 (`Shift + 클릭` 시 줄바꿈 이어붙이기), `+ 서식 저장`, `⚙ 관리`(수정·순서 이동·삭제), 자보/건보 모드별 목록 분리
  - Windows 데스크톱 앱(`.exe`)은 `%LOCALAPPDATA%\TonghapChart\cc-presets.json`(및 `.bak`)에 자동 저장되어 브라우저 기록 삭제나 새 버전 교체 후에도 유지되며, `💾 백업 / 📂 복원`으로 `.json` 파일 내보내기·가져오기(합치기/교체) 지원
- **서술형 입력칸 자동 높이 확장**: 엔터 줄바꿈 및 긴 문장 입력 시 자동 확장, 미리보기·복사 텍스트 줄바꿈 100% 일치
- **환자 유형별 날짜표 자동 생성** (`TA.산재.건보 날짜표 8주룰 이후 최종` 기준):
  - 건강보험: `( 건보 / 산재 )`
  - 일반 자보: `26.09.10~ (TA 경상 염좌 12~14급)`
  - 골절 자보: `( TA 골절 )` (입원기한 골절 연동 + 통원 골절 전환 칩)
- **Windows 데스크톱 앱 전용 기능 (`desktop/`)**:
  - **하이웍스(Hiworks) PC 메신저 Plan 다중 전송**: `치료플랜 복사`는 클립보드 복사만 수행하고 옆의 `💬 하이웍스 전송` 버튼으로 키워드 자동 체크 전송 팝업 호출(복사 시 팝업 자동 열기는 설정에서 기본 비활성화·선택 켜기), 기본 3개 채팅방(`xr방`, `진료실`, `입퇴원방`) 및 자유 편집·추가·삭제, 열린 창 스캐너, **안전모드(붙여넣기만) ↔ 즉시전송(바로 Enter)** 원클릭 토글, 2중 포커스 검증, `hiworks-config.json` 로컬 저장 (환자 정보·본문 미저장)
  - Windows 네이티브 **RTF(`CF_RTF`) + HTML + 텍스트** 동시 클립보드 복사로 병원 차트(`RichEdit`)에 엑셀과 동일한 검은 테두리 표 그대로 붙여넣기
  - 상단 **`📌 항상 위`** 창 고정 토글 버튼
  - 병원 로고(`#6D9475`) 기반 앱 아이콘(바탕화면·작업표시줄·창 제목표시줄)
  - 앱 실행 시 GitHub 최신 릴리즈 자동 확인 및 새 버전 알림 배너 (클릭 시 GitHub 릴리즈 페이지로 안내)

## 저장소 구조
- `YYMMDD 통합차트.html`: 단일 파일 차트 UI 및 차팅/날짜표/RTF/서식 저장/하이웍스 전송 모달 로직
- `desktop/`: Go + WebView2(`jchv/go-webview2`) 기반 Windows 단일 `.exe` 래퍼, Win32 클립보드, 하이웍스 창 탐색·전송(`hiworks_config.go`, `hiworks_sender.go`, `hiworks_win32_windows.go`), 로컬 서식 파일 저장(`presets.go`), 아이콘 리소스(`desktop/winres/`)
- `.github/workflows/build-windows.yml`: 푸시/PR/릴리즈 시 `windows-latest`에서 `YYMMDD 통합차트.exe` 자동 빌드 및 릴리즈 첨부
- `.github/workflows/release-asset.yml`: 릴리즈 시 `YYMMDD 통합차트.html` 자동 첨부
- `AGENTS.md`: 버전 동기화 규칙, 병원 차트 RTF 규격, 릴리즈 정책 등 AI 에이전트 작업 지침

## 버전 업데이트 및 릴리즈 흐름
1. 최신 `YYMMDD 통합차트.html` 수정 시 파일명·`<title>`·상단 주석·헤더 버전·`#changelogOverlay`·`APP_VERSION`·`desktop/winres/winres.json`·`README.md`를 함께 동기화합니다.
2. `main` 머지 후 GitHub Release(`v8.x`)를 게시하면 GitHub Actions가 약 1분 내에 `YYMMDD 통합차트.exe`와 `YYMMDD 통합차트.html`을 자동으로 릴리즈에 첨부합니다.
