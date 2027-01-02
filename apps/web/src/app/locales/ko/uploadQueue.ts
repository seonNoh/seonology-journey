/** 올리는 목록의 문구. `UploadManager`와 함께 나중에 받는다 */
export const uploadQueue = {
  uploadQueue: {
    title: '업로드',
    done: '{{count}}장을 올렸습니다.',
    state: {
      queued: '대기',
      hash: '확인 중',
      presign: '준비 중',
      put: '전송 중',
      poster: '미리보기 만드는 중',
      confirm: '등록 중',
      paused: '멈춤',
      done: '완료',
      duplicate: '이미 있음',
      error: '실패',
    },
    left: {
      seconds: '{{seconds}}초 남음',
      minutes: '{{minutes}}분 남음',
      hours: '{{hours}}시간 {{minutes}}분 남음',
    },
    reason: {
      network: '인터넷 연결이 끊겨 올리지 못했습니다.',
      storage: '사진 저장소에 올리지 못했습니다. 다시 시도해 주세요.',
      type: '올릴 수 없는 형식입니다. JPEG, PNG, WebP, HEIC, AVIF 사진과 MP4, MOV, WebM 동영상만 올릴 수 있습니다.',
      photoSize: '사진은 200MB까지 올릴 수 있습니다.',
      videoSize: '동영상은 4GB까지 올릴 수 있습니다.',
      empty: '내용이 없는 파일입니다.',
      unreadable: '파일을 읽지 못했습니다. 파일을 다시 선택해 주세요.',
    },
    pause: '멈춤',
    resume: '이어서',
    cancel: '취소',
    retry: '다시 올리기',
  },
}
