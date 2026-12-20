// SPDX-License-Identifier: Apache-2.0

//go:build linux

package main

/*
#cgo pkg-config: egl glesv2
#cgo CFLAGS: -DEGL_NO_X11

#include <EGL/egl.h>
#include <EGL/eglext.h>
#include <GLES3/gl3.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#ifndef EGL_PLATFORM_SURFACELESS_MESA
#define EGL_PLATFORM_SURFACELESS_MESA 0x31DD
#endif
#ifndef EGL_PLATFORM_DEVICE_EXT
#define EGL_PLATFORM_DEVICE_EXT 0x313F
#endif
#ifndef EGL_OPENGL_ES3_BIT
#define EGL_OPENGL_ES3_BIT 0x0040
#endif

typedef struct {
	EGLDisplay dpy;
	EGLContext ctx;
	EGLSurface surf;
	GLuint     fbo;
	GLuint     colorTex;
	int        width;
	int        height;
	int        isSRGB;
	char       backend[64];
	char       errBuf[256];
} snap_egl_t;

static void set_err(snap_egl_t *s, const char *msg, EGLint code) {
	if (!s) return;
	if (code != 0) {
		snprintf(s->errBuf, sizeof(s->errBuf), "%s (0x%x)", msg, (unsigned)code);
	} else {
		snprintf(s->errBuf, sizeof(s->errBuf), "%s", msg);
	}
}

static EGLDisplay open_headless_display(char *backendOut, size_t backendSz) {
	PFNEGLGETPLATFORMDISPLAYEXTPROC getPlat =
		(PFNEGLGETPLATFORMDISPLAYEXTPROC)eglGetProcAddress("eglGetPlatformDisplayEXT");

	// 1. Prefer EGL_PLATFORM_SURFACELESS_MESA (works in Wayland, X11, and pure headless CI).
	if (getPlat != NULL) {
		EGLDisplay dpy = getPlat(EGL_PLATFORM_SURFACELESS_MESA, EGL_DEFAULT_DISPLAY, NULL);
		if (dpy != EGL_NO_DISPLAY) {
			EGLint maj = 0, min = 0;
			if (eglInitialize(dpy, &maj, &min) == EGL_TRUE) {
				snprintf(backendOut, backendSz, "egl-surfaceless-%d.%d", maj, min);
				return dpy;
			}
		}
	}

	// 2. Fallback: EGL_EXT_device_enumeration + EGL_PLATFORM_DEVICE_EXT.
	PFNEGLQUERYDEVICESEXTPROC queryDevs =
		(PFNEGLQUERYDEVICESEXTPROC)eglGetProcAddress("eglQueryDevicesEXT");
	if (getPlat != NULL && queryDevs != NULL) {
		EGLDeviceEXT devs[8];
		EGLint numDevs = 0;
		if (queryDevs(8, devs, &numDevs) == EGL_TRUE && numDevs > 0) {
			for (EGLint i = 0; i < numDevs; i++) {
				EGLDisplay dpy = getPlat(EGL_PLATFORM_DEVICE_EXT, devs[i], NULL);
				if (dpy == EGL_NO_DISPLAY) {
					continue;
				}
				EGLint maj = 0, min = 0;
				if (eglInitialize(dpy, &maj, &min) == EGL_TRUE) {
					snprintf(backendOut, backendSz, "egl-device-%d-%d.%d", i, maj, min);
					return dpy;
				}
			}
		}
	}

	// 3. Last resort: EGL_DEFAULT_DISPLAY.
	EGLDisplay dpy = eglGetDisplay(EGL_DEFAULT_DISPLAY);
	if (dpy != EGL_NO_DISPLAY) {
		EGLint maj = 0, min = 0;
		if (eglInitialize(dpy, &maj, &min) == EGL_TRUE) {
			snprintf(backendOut, backendSz, "egl-default-%d.%d", maj, min);
			return dpy;
		}
	}
	return EGL_NO_DISPLAY;
}

static int snap_egl_init(snap_egl_t *s, int width, int height) {
	memset(s, 0, sizeof(*s));
	s->dpy = EGL_NO_DISPLAY;
	s->ctx = EGL_NO_CONTEXT;
	s->surf = EGL_NO_SURFACE;
	s->width = width;
	s->height = height;

	s->dpy = open_headless_display(s->backend, sizeof(s->backend));
	if (s->dpy == EGL_NO_DISPLAY) {
		set_err(s, "no headless EGL display available", eglGetError());
		return -1;
	}

	if (eglBindAPI(EGL_OPENGL_ES_API) != EGL_TRUE) {
		set_err(s, "eglBindAPI(ES) failed", eglGetError());
		return -1;
	}

	const char *exts = eglQueryString(s->dpy, EGL_EXTENSIONS);
	int hasSurfaceless = (exts != NULL && strstr(exts, "EGL_KHR_surfaceless_context") != NULL);

	EGLConfig cfg = NULL;
	EGLint ncfg = 0;

	// Try ES3 config first, then ES2.
	EGLint cfgAttribsES3[] = {
		EGL_RENDERABLE_TYPE, EGL_OPENGL_ES3_BIT,
		EGL_SURFACE_TYPE, hasSurfaceless ? 0 : EGL_PBUFFER_BIT,
		EGL_RED_SIZE, 8,
		EGL_GREEN_SIZE, 8,
		EGL_BLUE_SIZE, 8,
		EGL_ALPHA_SIZE, 8,
		EGL_NONE
	};
	if (eglChooseConfig(s->dpy, cfgAttribsES3, &cfg, 1, &ncfg) != EGL_TRUE || ncfg == 0) {
		EGLint cfgAttribsES2[] = {
			EGL_RENDERABLE_TYPE, EGL_OPENGL_ES2_BIT,
			EGL_SURFACE_TYPE, hasSurfaceless ? 0 : EGL_PBUFFER_BIT,
			EGL_RED_SIZE, 8,
			EGL_GREEN_SIZE, 8,
			EGL_BLUE_SIZE, 8,
			EGL_ALPHA_SIZE, 8,
			EGL_NONE
		};
		if (eglChooseConfig(s->dpy, cfgAttribsES2, &cfg, 1, &ncfg) != EGL_TRUE || ncfg == 0) {
			set_err(s, "eglChooseConfig failed", eglGetError());
			return -1;
		}
	}

	EGLint ctxAttribs3[] = { EGL_CONTEXT_CLIENT_VERSION, 3, EGL_NONE };
	s->ctx = eglCreateContext(s->dpy, cfg, EGL_NO_CONTEXT, ctxAttribs3);
	if (s->ctx == EGL_NO_CONTEXT) {
		EGLint ctxAttribs2[] = { EGL_CONTEXT_CLIENT_VERSION, 2, EGL_NONE };
		s->ctx = eglCreateContext(s->dpy, cfg, EGL_NO_CONTEXT, ctxAttribs2);
	}
	if (s->ctx == EGL_NO_CONTEXT) {
		set_err(s, "eglCreateContext failed", eglGetError());
		return -1;
	}

	if (!hasSurfaceless) {
		EGLint pbufAttribs[] = { EGL_WIDTH, 1, EGL_HEIGHT, 1, EGL_NONE };
		s->surf = eglCreatePbufferSurface(s->dpy, cfg, pbufAttribs);
		if (s->surf == EGL_NO_SURFACE) {
			set_err(s, "eglCreatePbufferSurface failed", eglGetError());
			return -1;
		}
	}

	if (eglMakeCurrent(s->dpy, s->surf, s->surf, s->ctx) != EGL_TRUE) {
		set_err(s, "eglMakeCurrent failed", eglGetError());
		return -1;
	}

	// Create offscreen FBO with sRGB8_ALPHA8 texture attachment (falls back to RGBA8).
	glGenTextures(1, &s->colorTex);
	glBindTexture(GL_TEXTURE_2D, s->colorTex);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_NEAREST);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_NEAREST);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);

	// Clear any prior GL error.
	while (glGetError() != GL_NO_ERROR) {}

	glTexImage2D(GL_TEXTURE_2D, 0, GL_SRGB8_ALPHA8, width, height, 0, GL_RGBA, GL_UNSIGNED_BYTE, NULL);
	if (glGetError() == GL_NO_ERROR) {
		s->isSRGB = 1;
	} else {
		glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA8, width, height, 0, GL_RGBA, GL_UNSIGNED_BYTE, NULL);
		s->isSRGB = 0;
	}

	glGenFramebuffers(1, &s->fbo);
	glBindFramebuffer(GL_FRAMEBUFFER, s->fbo);
	glFramebufferTexture2D(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_TEXTURE_2D, s->colorTex, 0);

	GLenum status = glCheckFramebufferStatus(GL_FRAMEBUFFER);
	if (status != GL_FRAMEBUFFER_COMPLETE) {
		set_err(s, "offscreen FBO incomplete", (EGLint)status);
		return -1;
	}

	glBindFramebuffer(GL_FRAMEBUFFER, 0);
	glBindTexture(GL_TEXTURE_2D, 0);
	return 0;
}

static int snap_egl_read_pixels(snap_egl_t *s, void *dst) {
	if (!s || !dst) return -1;
	glBindFramebuffer(GL_FRAMEBUFFER, s->fbo);
	glPixelStorei(GL_PACK_ALIGNMENT, 1);
	glReadPixels(0, 0, s->width, s->height, GL_RGBA, GL_UNSIGNED_BYTE, dst);
	GLenum err = glGetError();
	glBindFramebuffer(GL_FRAMEBUFFER, 0);
	if (err != GL_NO_ERROR) {
		set_err(s, "glReadPixels failed", (EGLint)err);
		return -1;
	}
	return 0;
}

static void snap_egl_destroy(snap_egl_t *s) {
	if (!s) return;
	if (s->dpy != EGL_NO_DISPLAY && s->ctx != EGL_NO_CONTEXT) {
		eglMakeCurrent(s->dpy, s->surf, s->surf, s->ctx);
		if (s->fbo != 0) {
			glDeleteFramebuffers(1, &s->fbo);
			s->fbo = 0;
		}
		if (s->colorTex != 0) {
			glDeleteTextures(1, &s->colorTex);
			s->colorTex = 0;
		}
		eglMakeCurrent(s->dpy, EGL_NO_SURFACE, EGL_NO_SURFACE, EGL_NO_CONTEXT);
		eglDestroyContext(s->dpy, s->ctx);
		s->ctx = EGL_NO_CONTEXT;
	}
	if (s->dpy != EGL_NO_DISPLAY && s->surf != EGL_NO_SURFACE) {
		eglDestroySurface(s->dpy, s->surf);
		s->surf = EGL_NO_SURFACE;
	}
	if (s->dpy != EGL_NO_DISPLAY) {
		eglTerminate(s->dpy);
		s->dpy = EGL_NO_DISPLAY;
	}
}
*/
import "C"

import (
	"fmt"
	"image"
	"image/color"
	"runtime"
	"unsafe"

	"github.com/NullPunktsystems/santokki/gpu"
	"github.com/NullPunktsystems/santokki/internal/gl"
	"github.com/NullPunktsystems/santokki/op"
)

type renderReq struct {
	ops  *op.Ops
	dst  *image.RGBA
	done chan error
}

type eglRenderer struct {
	size    image.Point
	backend string
	isSRGB  bool
	reqCh   chan renderReq
	quitCh  chan struct{}
	closed  chan struct{}
}

// NewRenderer creates a real headless EGL/OpenGL ES offscreen FBO renderer
// bound to a dedicated OS thread, driving Santokki's real gpu.New backend.
func NewRenderer(width, height int) (Renderer, error) {
	if width <= 0 || height <= 0 {
		return nil, fmt.Errorf("stk-snap: invalid render dimensions %dx%d", width, height)
	}

	type initRes struct {
		backend string
		isSRGB  bool
		err     error
	}
	initCh := make(chan initRes, 1)
	r := &eglRenderer{
		size:   image.Pt(width, height),
		reqCh:  make(chan renderReq),
		quitCh: make(chan struct{}),
		closed: make(chan struct{}),
	}

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(r.closed)

		var state C.snap_egl_t
		if C.snap_egl_init(&state, C.int(width), C.int(height)) != 0 {
			errMsg := C.GoString(&state.errBuf[0])
			C.snap_egl_destroy(&state)
			initCh <- initRes{err: fmt.Errorf("stk-snap: headless EGL init failed: %s", errMsg)}
			return
		}
		defer C.snap_egl_destroy(&state)

		gp, err := gpu.New(gpu.OpenGL{Shared: true})
		if err != nil {
			initCh <- initRes{err: fmt.Errorf("stk-snap: gpu.New(OpenGL) failed: %w", err)}
			return
		}
		defer gp.Release()

		initCh <- initRes{
			backend: C.GoString(&state.backend[0]),
			isSRGB:  state.isSRGB != 0,
		}

		target := gpu.OpenGLRenderTarget(gl.Framebuffer{V: uint(state.fbo)})
		rawBuf := make([]byte, width*height*4)

		for {
			select {
			case <-r.quitCh:
				return
			case req := <-r.reqCh:
				if req.dst == nil || req.dst.Bounds().Dx() != width || req.dst.Bounds().Dy() != height {
					req.done <- fmt.Errorf("stk-snap: destination image must be %dx%d", width, height)
					continue
				}
				gp.Clear(color.NRGBA{A: 0xff})
				if err := gp.Frame(req.ops, target, r.size); err != nil {
					req.done <- fmt.Errorf("stk-snap: gpu.Frame failed: %w", err)
					continue
				}
				if C.snap_egl_read_pixels(&state, unsafe.Pointer(&rawBuf[0])) != 0 {
					req.done <- fmt.Errorf("stk-snap: %s", C.GoString(&state.errBuf[0]))
					continue
				}
				// Flip Y vertically (OpenGL origin is bottom-left, image.RGBA is top-left).
				stride := width * 4
				for y := range height {
					srcOff := (height - 1 - y) * stride
					dstOff := y * req.dst.Stride
					copy(req.dst.Pix[dstOff:dstOff+stride], rawBuf[srcOff:srcOff+stride])
				}
				req.done <- nil
			}
		}
	}()

	res := <-initCh
	if res.err != nil {
		return nil, res.err
	}
	r.backend = res.backend
	r.isSRGB = res.isSRGB
	return r, nil
}

func (r *eglRenderer) Size() image.Point {
	return r.size
}

func (r *eglRenderer) Render(frame *op.Ops, dst *image.RGBA) error {
	done := make(chan error, 1)
	r.reqCh <- renderReq{ops: frame, dst: dst, done: done}
	return <-done
}

func (r *eglRenderer) Release() {
	close(r.quitCh)
	<-r.closed
}
