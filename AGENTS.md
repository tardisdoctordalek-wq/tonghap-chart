# AGENTS.md — 통합차트 프로젝트 작업 규칙

이 저장소의 통합차트 HTML 파일을 수정할 때는 항상 다음 규칙을 따르세요:

1. **최신 파일 기준 작업**: 저장소 루트에 있는 가장 최신 `YYMMDD 통합차트.html` 파일을 기준으로 작업합니다. (업로드 폴더에 이전 날짜 파일이 남아 있더라도 저장소의 최신 파일을 우선 확인하세요.)
2. **버전 및 제목 동기화 필수**: 기능 추가·수정 시 별도 지시가 없어도 오늘 날짜 기준으로 아래 6가지를 함께 업데이트합니다.
   - 파일명: `YYMMDD 통합차트.html` (날짜가 바뀌면 새 파일명으로 갱신하고 이전 날짜 파일은 `git mv`로 이동하여 히스토리 유지)
   - HTML `<title>YYMMDD 통합차트</title>`
   - 파일 상단 HTML 주석 `<!-- [YYMMDD 업데이트] ... -->`
   - 상단 헤더 `last updated YYYY.MM.DD v7.x`
   - `#changelogOverlay` (`📋 수정내역` 팝업) 최상단에 신규 버전 `(최신)` 추가 및 직전 버전의 `(최신)` 제거
   - 스크립트 상수 `APP_VERSION` (`'7.x'`) — GitHub 릴리즈 태그(`v7.x`)와 비교하는 기준 버전
3. **아티팩트 카드 제공**: 수정 완료 후에는 사용자가 채팅창에서 바로 미리보기·다운로드할 수 있도록 아티팩트 디렉터리에 `YYMMDD 통합차트.html` (`UserFacing: true`, `RequestFeedback: false`)을 함께 생성합니다.
4. **기존 디자인·코드 규칙 유지**: 단일 HTML 파일 구조, 라이트/다크 모드 CSS 변수(`var(--surface)`, `var(--border)` 등), 기존 복사 함수(`doCopy`) 및 상태 초기화(`setChartMode`) 패턴을 유지합니다.
5. **Windows 데스크톱 앱(`.exe`) 릴리즈 연동**: `desktop/`의 Go WebView2 래퍼는 최신 `YYMMDD 통합차트.html`을 임베드해 단일 `.exe`로 빌드합니다. GitHub 릴리즈(`v7.x`)를 게시하면 `.github/workflows/build-windows.yml`이 자동으로 `YYMMDD 통합차트.exe`를 빌드해 릴리즈에 첨부하며, 앱 실행 시 `APP_VERSION`과 최신 릴리즈 태그를 비교해 상단 업데이트 알림 배너(클릭 시 기본 브라우저로 새 `.exe` 다운로드)를 표시합니다.
