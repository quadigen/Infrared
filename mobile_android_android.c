#include <jni.h>

#include <stdlib.h>

const char* infrared_get_utf(void* env, void* value) {
    JNIEnv* jni_env = (JNIEnv*)env;
    jstring jni_value = (jstring)value;
    if (jni_value == NULL) return NULL;
    return (*jni_env)->GetStringUTFChars(jni_env, jni_value, NULL);
}

void infrared_release_utf(void* env, void* value, const char* chars) {
    JNIEnv* jni_env = (JNIEnv*)env;
    jstring jni_value = (jstring)value;
    if (jni_value != NULL && chars != NULL) {
        (*jni_env)->ReleaseStringUTFChars(jni_env, jni_value, chars);
    }
}

void* infrared_new_string(void* env, const char* value) {
    JNIEnv* jni_env = (JNIEnv*)env;
    return (*jni_env)->NewStringUTF(jni_env, value);
}
