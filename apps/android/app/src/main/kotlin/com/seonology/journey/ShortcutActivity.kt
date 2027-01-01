package com.seonology.journey

import android.app.Activity
import android.content.Intent
import android.os.Bundle

/**
 * 바로가기를 [MainActivity]로 넘기고 바로 닫는다. 화면은 없다.
 * 시스템은 바로가기가 여는 Activity의 작업에 있던 화면을 모두 닫는다. 이 Activity만 다른 작업에 두어(`taskAffinity=""`),
 * 앱이 떠 있으면 입력하던 화면을 남긴 채 `onNewIntent`로 들어간다.
 */
class ShortcutActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        startActivity(
            Intent(this, MainActivity::class.java)
                .putExtra(AppShortcut.EXTRA, intent.getStringExtra(AppShortcut.EXTRA))
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP or Intent.FLAG_ACTIVITY_SINGLE_TOP),
        )
        finish()
    }
}
