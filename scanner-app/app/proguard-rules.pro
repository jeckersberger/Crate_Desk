# Gson reads and writes these classes by field name: server messages and also the drafts, protocols and
# queue entries stored on the device. Renamed fields would make stored bookings unreadable after an update.
-keepattributes Signature,InnerClasses,EnclosingMethod,*Annotation*
-keep class com.rentflow.scanner.** { *; }
-keep class com.google.gson.** { *; }
-keep,allowobfuscation,allowshrinking class com.google.gson.reflect.TypeToken
-keep,allowobfuscation,allowshrinking class * extends com.google.gson.reflect.TypeToken

# Room
-keep class * extends androidx.room.RoomDatabase

# The device firmware provides android.device.*; the bundled classes are only placeholders with the same
# name. Renaming or inlining them would silence the scanner in release builds. The RFID driver uses JNI.
-keep class android.device.** { *; }
-keep class com.rfid.** { *; }
-keep class com.iflytek.rfiddrive.** { *; }
-dontwarn android.device.**
