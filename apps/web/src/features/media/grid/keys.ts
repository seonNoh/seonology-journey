/** 글자를 입력하거나 동영상을 조작하는 중이거나 브라우저 단축키이면 화면의 단축키로 쓰지 않는다 */
export function isTyping(e: KeyboardEvent): boolean {
  if (e.ctrlKey || e.metaKey || e.altKey || e.isComposing) return true
  const el = e.target
  return el instanceof Element && el.closest('input,textarea,select,video') !== null
}
