// SPDX-License-Identifier: Unlicense OR MIT

//go:build darwin || linux || freebsd || openbsd

package gl

/*
#cgo CFLAGS: -Werror

typedef unsigned int GLuint;
typedef char GLchar;
typedef int GLint;
typedef int GLsizei;

static void noopShaderSource(GLuint shader, GLsizei count, const GLchar *const*string, const GLint *length) {
	(void)shader;
	(void)count;
	(void)string;
	(void)length;
}

static void *getNoopShaderSource(void) {
	return (void *)noopShaderSource;
}
*/
import "C"

import "unsafe"

func newNoopShaderSourceFunctions() *Functions {
	f := &Functions{}
	*(*unsafe.Pointer)(unsafe.Pointer(&f.glShaderSource)) = C.getNoopShaderSource()
	return f
}
