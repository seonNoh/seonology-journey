# kotlinx.serialization, Retrofit, OkHttp, Room, Hilt, Tink, Firebase, Play 지도의 규칙은 각 라이브러리에 들어 있다.
# AppAuth는 규칙이 없지만 리플렉션을 쓰지 않고, 매니페스트에 적힌 Activity는 AAPT가 만든 규칙으로 유지된다.
# 새 라이브러리를 넣은 뒤 R8이 app/build/outputs/mapping/release/missing_rules.txt를 만들면 그 내용만 추가한다.
-keepattributes SourceFile,LineNumberTable
