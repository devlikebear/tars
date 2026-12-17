# TARS 유지보수 중단 (wind-down)

## 의도
2026-12-17 TARS·Moltloop 비교 평가(Antigravity 세션) 뒤 결정: 주력은 Moltloop, TARS는 쓰지 않는다.
쓰지 않는 코드를 리팩토링하는 것은 비용만 들기 때문에, TARS는 정리하고 닫는다. 이유: TARS 개발 속도가 너무 느리다.
TARS 패턴(devmemory의 인용·재검증 기억, focusprobe의 CI 실패 로그 추출)을 Moltloop로 옮기는 일은 별도 계획으로 Moltloop 저장소에서 진행한다.

## 목표 / 비목표
- 목표: 이 컴퓨터에서 TARS가 더 돌지 않는다. 저장소를 처음 보는 사람이 유지보수가 중단됐고 후속이 Moltloop라는 것을 바로 안다. 새 릴리스가 나가지 않는다.
- 비목표: 코드 삭제·리팩토링, CLAUDE.md 축소, 배포 회수(Homebrew tap, winget, App Store). 이미 설치한 사람의 앱은 그대로 동작한다.
- 반목표: 되돌리기 어려운 일. 저장소는 삭제하지 않고 보관(archive)만 한다(보관 해제 한 번으로 되돌릴 수 있다).

## 접근
검토한 셋: ① 조용히 멈춤(서비스 중지 + 안내 + 저장소 보관), ② ①에 더해 배포 회수, ③ 서비스·CI만 끔.
**①을 택함** — 외부 사용자가 사실상 없어(스타 6, 포크 0, 열린 이슈 0) 배포 회수의 이득이 없고, ①은 되돌리기 쉽다.

## 단계 (순서가 중요: 보관하면 저장소가 읽기 전용이 된다)
1. README.md 맨 위와 CLAUDE.md 맨 위에 짧은 안내를 넣는다: 2026-12-17부로 유지보수 중단, 후속은 Moltloop, 마지막 릴리스 v0.79.0.
   VERSION.txt는 올리지 않는다(올리면 릴리스가 나간다). main에 바로 커밋·push.
2. 이 컴퓨터의 서비스를 멈춘다: `tars service stop`(LaunchAgent 언로드). plist 파일은 남겨 둔다(다시 켜려면 `tars service start`). `TARS.app`은 실행하면 서버를 다시 띄우므로 로그인 항목에 있으면 뺀다.
3. GitHub에서 `devlikebear/tars`를 보관 처리한다(`gh repo archive`). 보관된 저장소에서는 예약 CodeQL을 포함해 Actions가 돌지 않으므로 워크플로는 따로 고치지 않는다.

## 빌더 몫
안내 문구(영어 README, 한국어/영어 혼용 CLAUDE.md에 맞춰), 로그인 항목 확인 방법.
