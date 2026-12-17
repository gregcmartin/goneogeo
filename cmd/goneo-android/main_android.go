// Build as a shared library with the Android NDK. All calls come from the
// single emulation HandlerThread, including lifecycle and save operations.
package main

/*
#include <jni.h>
static void readChars(JNIEnv *env, jstring s, jchar *buf, int n) {
    (*env)->GetStringRegion(env, s, 0, n, buf);
}
static int length(JNIEnv *env, jstring s) {
    return (*env)->GetStringLength(env, s);
}
static jstring newString(JNIEnv *env, jchar *chars, int n) {
    return (*env)->NewString(env, chars, n);
}
static void *buffer(JNIEnv *env, jobject b, int size) {
    if ((*env)->GetDirectBufferCapacity(env, b) != size) return NULL;
    return (*env)->GetDirectBufferAddress(env, b);
}
*/
import "C"

import (
	"errors"
	"os"
	"unicode/utf16"
	"unsafe"

	"github.com/gregcmartin/goneogeo/internal/tv"
)

func main() {}

var game *tv.Game

func readString(env *C.JNIEnv, s C.jstring) string {
	n := C.length(env, s)
	buf := make([]uint16, n)
	C.readChars(env, s, (*C.jchar)(unsafe.Pointer(unsafe.SliceData(buf))), n)
	return string(utf16.Decode(buf))
}

func message(env *C.JNIEnv, err error) C.jstring {
	if err == nil {
		return 0
	}
	buf := utf16.Encode([]rune(err.Error()))
	return C.newString(env, (*C.jchar)(unsafe.Pointer(unsafe.SliceData(buf))), C.int(len(buf)))
}

//export Java_io_github_gregcmartin_goneo_Core_open
func Java_io_github_gregcmartin_goneo_Core_open(env *C.JNIEnv, _ C.jclass, root, path C.jstring, baja C.jboolean) C.jstring {
	if game != nil {
		return message(env, errors.New("close the current game first"))
	}
	if err := os.Setenv("XDG_CONFIG_HOME", readString(env, root)); err != nil {
		return message(env, err)
	}
	var err error
	game, err = tv.Open(readString(env, path), baja != 0)
	return message(env, err)
}

//export Java_io_github_gregcmartin_goneo_Core_ready
func Java_io_github_gregcmartin_goneo_Core_ready(env *C.JNIEnv, _ C.jclass) C.jboolean {
	if game != nil {
		return 1
	}
	return 0
}

//export Java_io_github_gregcmartin_goneo_Core_step
func Java_io_github_gregcmartin_goneo_Core_step(env *C.JNIEnv, _ C.jclass, p1, p2, remote C.jint, video, audio C.jobject) C.jstring {
	v := C.buffer(env, video, tv.VideoBytes)
	a := C.buffer(env, audio, tv.AudioBytes)
	if v == nil || a == nil {
		return message(env, errors.New("invalid direct buffers"))
	}
	err := game.Step(int(p1), int(p2), int(remote), unsafe.Slice((*byte)(v), tv.VideoBytes), unsafe.Slice((*byte)(a), tv.AudioBytes))
	return message(env, err)
}

//export Java_io_github_gregcmartin_goneo_Core_pause
func Java_io_github_gregcmartin_goneo_Core_pause(env *C.JNIEnv, _ C.jclass, closeGame C.jboolean) C.jstring {
	if game == nil {
		return 0
	}
	err := game.Pause()
	if closeGame != 0 {
		game = nil
	}
	return message(env, err)
}

//export Java_io_github_gregcmartin_goneo_Core_reset
func Java_io_github_gregcmartin_goneo_Core_reset(env *C.JNIEnv, _ C.jclass) { game.Reset() }

//export Java_io_github_gregcmartin_goneo_Core_slot
func Java_io_github_gregcmartin_goneo_Core_slot(env *C.JNIEnv, _ C.jclass, number C.jint, save C.jboolean) C.jstring {
	if save != 0 {
		return message(env, game.Save(int(number)))
	}
	return message(env, game.Load(int(number)))
}
