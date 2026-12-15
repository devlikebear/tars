// Archiving and deleting a focus task with what it left behind
// (FocusTaskCleanup.svelte, the board's row actions and archived list).
// Paths and branch names are content and never go through here.
export const focusTaskCleanupEn = {
  archive: 'Archive',
  delete: 'Delete',
  restore: 'Restore',
  actionsLabel: 'Task actions',
  title: {
    archive: 'Archive this task?',
    delete: 'Delete this task?',
  },
  intro: {
    archive: 'The task leaves the board and these are removed. Its conversation is kept; you can restore it from Archived tasks.',
    delete: 'The task, its conversation and these are removed. This cannot be undone.',
  },
  loading: 'Reading what the task left…',
  nothing: 'Nothing else to remove.',
  kinds: {
    worktree: 'Worktree',
    local_branch: 'Local branch',
    remote_branch: 'Remote branch',
    temp_dir: 'Temporary files',
    artifacts: 'Artifacts',
  } as Record<string, string>,
  kept: (why: string) => `Kept: ${why}`,
  warnings: 'Before you go on',
  force: 'Stop the task first, then go on',
  forceHint: 'It is still working. Nothing is removed unless you tick this.',
  changed: 'What the task left changed since this was shown. Check the list again.',
  confirm: {
    archive: 'Archive',
    delete: 'Delete for good',
  },
  cancel: 'Cancel',
  working: 'Working…',
  failed: (msg: string) => `Could not finish: ${msg}`,
  partly: (n: number) => `${n} item${n === 1 ? '' : 's'} could not be removed.`,
  archivedGroup: 'Archived tasks',
  showArchived: (n: number) => `Show ${n} archived task${n === 1 ? '' : 's'}`,
  hideArchived: 'Hide archived tasks',
}

export type FocusTaskCleanupTranslations = typeof focusTaskCleanupEn

export const focusTaskCleanupKo: FocusTaskCleanupTranslations = {
  archive: '보관',
  delete: '삭제',
  restore: '되돌리기',
  actionsLabel: '작업 동작',
  title: {
    archive: '이 작업을 보관할까요?',
    delete: '이 작업을 삭제할까요?',
  },
  intro: {
    archive: '작업은 보드에서 빠지고 아래 항목이 지워집니다. 대화 기록은 남고, 보관된 작업에서 되돌릴 수 있습니다.',
    delete: '작업과 대화 기록, 아래 항목이 모두 지워집니다. 되돌릴 수 없습니다.',
  },
  loading: '작업이 남긴 것을 읽는 중…',
  nothing: '더 지울 것이 없습니다.',
  kinds: {
    worktree: '워크트리',
    local_branch: '로컬 브랜치',
    remote_branch: '원격 브랜치',
    temp_dir: '임시 파일',
    artifacts: '아티팩트',
  },
  kept: (why: string) => `남김: ${why}`,
  warnings: '진행하기 전에',
  force: '작업을 먼저 멈추고 진행',
  forceHint: '아직 작업 중입니다. 이 항목을 체크해야만 지웁니다.',
  changed: '보여 준 뒤로 작업이 남긴 것이 바뀌었습니다. 목록을 다시 확인하세요.',
  confirm: {
    archive: '보관',
    delete: '영구 삭제',
  },
  cancel: '취소',
  working: '처리 중…',
  failed: (msg: string) => `끝내지 못했습니다: ${msg}`,
  partly: (n: number) => `${n}개 항목을 지우지 못했습니다.`,
  archivedGroup: '보관된 작업',
  showArchived: (n: number) => `보관된 작업 ${n}개 보기`,
  hideArchived: '보관된 작업 숨기기',
}
