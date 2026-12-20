// SPDX-License-Identifier: Unlicense OR MIT

//go:build linux

package opengl

/*
#cgo CFLAGS: -Werror
#cgo LDFLAGS: -ldl

#define _GNU_SOURCE
#include <dlfcn.h>
#include <stddef.h>
#include <stdint.h>

typedef int32_t sk_EGLint;
typedef unsigned int sk_EGLenum;
typedef unsigned int sk_EGLBoolean;
typedef void *sk_EGLDisplay;
typedef void *sk_EGLContext;
typedef void *sk_EGLClientBuffer;
typedef void *sk_EGLImageKHR;
typedef unsigned int sk_GLenum;

enum {
	SK_EGL_EXTENSIONS                     = 0x3055,
	SK_EGL_NONE                           = 0x3038,
	SK_EGL_HEIGHT                         = 0x3056,
	SK_EGL_WIDTH                          = 0x3057,
	SK_EGL_GL_COLORSPACE_KHR              = 0x309D,
	SK_EGL_GL_COLORSPACE_SRGB_KHR         = 0x3089,
	SK_EGL_LINUX_DMA_BUF_EXT              = 0x3270,
	SK_EGL_LINUX_DRM_FOURCC_EXT           = 0x3271,
	SK_EGL_DMA_BUF_PLANE0_FD_EXT          = 0x3272,
	SK_EGL_DMA_BUF_PLANE0_OFFSET_EXT      = 0x3273,
	SK_EGL_DMA_BUF_PLANE0_PITCH_EXT       = 0x3274,
	SK_EGL_DMA_BUF_PLANE0_MODIFIER_LO_EXT = 0x3443,
	SK_EGL_DMA_BUF_PLANE0_MODIFIER_HI_EXT = 0x3444,
	SK_GL_TEXTURE_2D                      = 0x0DE1
};

typedef sk_EGLDisplay (*sk_PFNEGLGETCURRENTDISPLAYPROC)(void);
typedef const char *(*sk_PFNEGLQUERYSTRINGPROC)(sk_EGLDisplay dpy, sk_EGLint name);
typedef sk_EGLint (*sk_PFNEGLGETERRORPROC)(void);
typedef void *(*sk_PFNEGLGETPROCADDRESSPROC)(const char *procname);
typedef sk_EGLImageKHR (*sk_PFNEGLCREATEIMAGEKHRPROC)(
	sk_EGLDisplay dpy, sk_EGLContext ctx, sk_EGLenum target,
	sk_EGLClientBuffer buffer, const sk_EGLint *attrib_list);
typedef sk_EGLBoolean (*sk_PFNEGLDESTROYIMAGEKHRPROC)(sk_EGLDisplay dpy, sk_EGLImageKHR image);
typedef void (*sk_PFNGLEGLIMAGETARGETTEXTURE2DOESPROC)(sk_GLenum target, sk_EGLImageKHR image);

typedef struct {
	sk_PFNEGLGETCURRENTDISPLAYPROC        getCurrentDisplay;
	sk_PFNEGLQUERYSTRINGPROC              queryString;
	sk_PFNEGLGETERRORPROC                 getError;
	sk_PFNEGLGETPROCADDRESSPROC           getProcAddress;
	sk_PFNEGLCREATEIMAGEKHRPROC           createImageKHR;
	sk_PFNEGLDESTROYIMAGEKHRPROC          destroyImageKHR;
	sk_PFNGLEGLIMAGETARGETTEXTURE2DOESPROC imageTargetTexture2DOES;
} sk_dmabuf_procs;

static void *sk_lookup_sym(void *lib, const char *name) {
	void *p = dlsym(RTLD_DEFAULT, name);
	if (p == NULL && lib != NULL) {
		p = dlsym(lib, name);
	}
	return p;
}

static void *sk_lookup_egl_proc(sk_PFNEGLGETPROCADDRESSPROC gpa, void *lib, const char *name) {
	void *p = NULL;
	if (gpa != NULL) {
		p = gpa(name);
	}
	if (p == NULL) {
		p = sk_lookup_sym(lib, name);
	}
	return p;
}

static int sk_dmabuf_init(sk_dmabuf_procs *out, void **outDpy, const char **outExts) {
	*outDpy = NULL;
	*outExts = NULL;

	void *eglLib = dlopen("libEGL.so.1", RTLD_LAZY | RTLD_LOCAL | RTLD_NOLOAD);

	out->getCurrentDisplay = (sk_PFNEGLGETCURRENTDISPLAYPROC)sk_lookup_sym(eglLib, "eglGetCurrentDisplay");
	out->queryString = (sk_PFNEGLQUERYSTRINGPROC)sk_lookup_sym(eglLib, "eglQueryString");
	out->getError = (sk_PFNEGLGETERRORPROC)sk_lookup_sym(eglLib, "eglGetError");
	out->getProcAddress = (sk_PFNEGLGETPROCADDRESSPROC)sk_lookup_sym(eglLib, "eglGetProcAddress");

	if (out->getCurrentDisplay == NULL || out->queryString == NULL || out->getProcAddress == NULL) {
		if (eglLib != NULL) {
			dlclose(eglLib);
		}
		return 0;
	}

	sk_EGLDisplay dpy = out->getCurrentDisplay();
	if (dpy == NULL) {
		if (eglLib != NULL) {
			dlclose(eglLib);
		}
		return 0;
	}

	const char *exts = out->queryString(dpy, SK_EGL_EXTENSIONS);
	if (exts == NULL) {
		if (eglLib != NULL) {
			dlclose(eglLib);
		}
		return 0;
	}

	out->createImageKHR = (sk_PFNEGLCREATEIMAGEKHRPROC)sk_lookup_egl_proc(out->getProcAddress, eglLib, "eglCreateImageKHR");
	out->destroyImageKHR = (sk_PFNEGLDESTROYIMAGEKHRPROC)sk_lookup_egl_proc(out->getProcAddress, eglLib, "eglDestroyImageKHR");
	out->imageTargetTexture2DOES = (sk_PFNGLEGLIMAGETARGETTEXTURE2DOESPROC)sk_lookup_egl_proc(out->getProcAddress, eglLib, "glEGLImageTargetTexture2DOES");

	if (eglLib != NULL) {
		dlclose(eglLib);
	}

	if (out->createImageKHR == NULL || out->destroyImageKHR == NULL || out->imageTargetTexture2DOES == NULL) {
		return 0;
	}

	*outDpy = dpy;
	*outExts = exts;
	return 1;
}

static sk_EGLImageKHR sk_dmabuf_create_image(
	const sk_dmabuf_procs *p,
	sk_EGLDisplay dpy,
	const sk_EGLint *attribs,
	sk_EGLint *outErr)
{
	sk_EGLImageKHR img = p->createImageKHR(dpy, NULL, SK_EGL_LINUX_DMA_BUF_EXT, NULL, attribs);
	if (img == NULL && p->getError != NULL && outErr != NULL) {
		*outErr = p->getError();
	}
	return img;
}

static void sk_dmabuf_destroy_image(const sk_dmabuf_procs *p, sk_EGLDisplay dpy, sk_EGLImageKHR img) {
	if (p != NULL && p->destroyImageKHR != NULL && dpy != NULL && img != NULL) {
		p->destroyImageKHR(dpy, img);
	}
}

static void sk_dmabuf_bind_texture(const sk_dmabuf_procs *p, sk_EGLImageKHR img) {
	if (p != NULL && p->imageTargetTexture2DOES != NULL && img != NULL) {
		p->imageTargetTexture2DOES(SK_GL_TEXTURE_2D, img);
	}
}
*/
import "C"

import (
	"fmt"
	"unsafe"

	"github.com/NullPunktsystems/santokki/gpu/internal/driver"
	"github.com/NullPunktsystems/santokki/internal/gl"
)

type dmabufLoader struct {
	supported     bool
	hasModifiers  bool
	hasColorspace bool
	dpy           unsafe.Pointer
	procs         C.sk_dmabuf_procs
}

func initDMABUFLoader(glExts []string) dmabufLoader {
	if !hasExtension(glExts, "GL_OES_EGL_image") {
		return dmabufLoader{}
	}
	var procs C.sk_dmabuf_procs
	var dpy unsafe.Pointer
	var cExts *C.char
	if C.sk_dmabuf_init(&procs, &dpy, &cExts) == 0 {
		return dmabufLoader{}
	}
	eglExts := C.GoString(cExts)
	if !hasExtToken(eglExts, "EGL_EXT_image_dma_buf_import") {
		return dmabufLoader{}
	}
	return dmabufLoader{
		supported:     true,
		hasModifiers:  hasExtToken(eglExts, "EGL_EXT_image_dma_buf_import_modifiers"),
		hasColorspace: hasExtToken(eglExts, "EGL_EXT_image_gl_colorspace"),
		dpy:           dpy,
		procs:         procs,
	}
}

func (l *dmabufLoader) destroyImage(dpy, img unsafe.Pointer) {
	if l == nil || !l.supported || dpy == nil || img == nil {
		return
	}
	C.sk_dmabuf_destroy_image(&l.procs, C.sk_EGLDisplay(dpy), C.sk_EGLImageKHR(img))
}

func (b *Backend) importDMABUF(desc driver.ExternalTextureDesc) (driver.Texture, error) {
	glErr(b.funcs)

	var attribs [19]C.sk_EGLint
	n := 0
	put := func(k, v C.sk_EGLint) {
		attribs[n] = k
		attribs[n+1] = v
		n += 2
	}
	put(C.SK_EGL_WIDTH, C.sk_EGLint(desc.Width))
	put(C.SK_EGL_HEIGHT, C.sk_EGLint(desc.Height))
	put(C.SK_EGL_LINUX_DRM_FOURCC_EXT, C.sk_EGLint(int32(desc.DMABUFFourCC)))
	put(C.SK_EGL_DMA_BUF_PLANE0_FD_EXT, C.sk_EGLint(desc.DMABUFFD))
	put(C.SK_EGL_DMA_BUF_PLANE0_OFFSET_EXT, C.sk_EGLint(int32(desc.DMABUFOffset)))
	put(C.SK_EGL_DMA_BUF_PLANE0_PITCH_EXT, C.sk_EGLint(desc.Stride))
	if b.dmabuf.hasModifiers && desc.DMABUFModifier != drmFormatModInvalid {
		put(C.SK_EGL_DMA_BUF_PLANE0_MODIFIER_LO_EXT, C.sk_EGLint(int32(uint32(desc.DMABUFModifier))))
		put(C.SK_EGL_DMA_BUF_PLANE0_MODIFIER_HI_EXT, C.sk_EGLint(int32(uint32(desc.DMABUFModifier>>32))))
	}
	baseN := n
	wantSRGB := desc.Format == driver.ExternalFormatSRGBA && b.dmabuf.hasColorspace
	if wantSRGB {
		put(C.SK_EGL_GL_COLORSPACE_KHR, C.SK_EGL_GL_COLORSPACE_SRGB_KHR)
	}
	attribs[n] = C.SK_EGL_NONE

	var eglErr C.sk_EGLint
	eglImg := C.sk_dmabuf_create_image(&b.dmabuf.procs, C.sk_EGLDisplay(b.dmabuf.dpy), &attribs[0], &eglErr)
	isSRGB := wantSRGB && eglImg != nil
	if eglImg == nil && wantSRGB {
		// Retry without EGL_GL_COLORSPACE_KHR if the driver rejects sRGB on this fourcc/modifier.
		attribs[baseN] = C.SK_EGL_NONE
		eglErr = 0
		eglImg = C.sk_dmabuf_create_image(&b.dmabuf.procs, C.sk_EGLDisplay(b.dmabuf.dpy), &attribs[0], &eglErr)
	}
	if eglImg == nil {
		return nil, fmt.Errorf("opengl: eglCreateImageKHR(DMABUF) failed (eglError=0x%x)", uint32(eglErr))
	}

	triple := textureTriple{gl.RGBA8, gl.RGBA, gl.UNSIGNED_BYTE}
	if isSRGB && b.srgbaTriple.internalFormat != 0 {
		triple = b.srgbaTriple
	}
	// Guarantee sRGB decode when ExternalFormatSRGBA is requested: if the EGL
	// driver lacks EGL_EXT_image_gl_colorspace or rejects EGL_GL_COLORSPACE_SRGB_KHR
	// on this DMABUF fourcc/modifier, enable the shader srgbToLinear fallback so
	// GL_FRAMEBUFFER_SRGB never double-gamma-encodes the texture.
	softwareSRGB := desc.Format == driver.ExternalFormatSRGBA && !isSRGB
	tex := &texture{
		backend:            b,
		obj:                b.funcs.CreateTexture(),
		triple:             triple,
		width:              desc.Width,
		height:             desc.Height,
		bindings:           driver.BufferBindingTexture,
		softwareSRGBDecode: softwareSRGB,
		eglDisplay:         b.dmabuf.dpy,
		eglImage:           unsafe.Pointer(eglImg),
	}
	b.BindTexture(0, tex)
	minFilter := gl.LINEAR
	if desc.MinFilter == driver.FilterNearest {
		minFilter = gl.NEAREST
	}
	magFilter := gl.LINEAR
	if desc.MagFilter == driver.FilterNearest {
		magFilter = gl.NEAREST
	}
	b.funcs.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, magFilter)
	b.funcs.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, minFilter)
	b.funcs.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE)
	b.funcs.TexParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE)

	C.sk_dmabuf_bind_texture(&b.dmabuf.procs, eglImg)
	if err := glErr(b.funcs); err != nil {
		tex.Release()
		return nil, fmt.Errorf("opengl: glEGLImageTargetTexture2DOES failed: %w", err)
	}
	return tex, nil
}
