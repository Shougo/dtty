// OpenGL 3.3 core backend of glr. See glr.h and glr.go.
#include <string.h>
#include "glr.h"

typedef unsigned int GLenum;
typedef unsigned int GLuint;
typedef int GLint;
typedef int GLsizei;
typedef float GLfloat;
typedef unsigned char GLubyte;
typedef unsigned char GLboolean;
typedef unsigned int GLbitfield;
typedef char GLchar;
typedef ptrdiff_t GLsizeiptr;
typedef ptrdiff_t GLintptr;

#define GL_ZERO 0
#define GL_ONE 1
#define GL_TRIANGLE_STRIP 0x0005
#define GL_SRC_ALPHA 0x0302
#define GL_ONE_MINUS_SRC_ALPHA 0x0303
#define GL_CULL_FACE 0x0B44
#define GL_DEPTH_TEST 0x0B71
#define GL_DITHER 0x0BD0
#define GL_BLEND 0x0BE2
#define GL_SCISSOR_TEST 0x0C11
#define GL_UNPACK_ROW_LENGTH 0x0CF2
#define GL_UNPACK_ALIGNMENT 0x0CF5
#define GL_MAX_TEXTURE_SIZE 0x0D33
#define GL_TEXTURE_2D 0x0DE1
#define GL_UNSIGNED_BYTE 0x1401
#define GL_FLOAT 0x1406
#define GL_RGBA 0x1908
#define GL_VENDOR 0x1F00
#define GL_RENDERER 0x1F01
#define GL_VERSION 0x1F02
#define GL_NEAREST 0x2600
#define GL_LINEAR 0x2601
#define GL_TEXTURE_MAG_FILTER 0x2800
#define GL_TEXTURE_MIN_FILTER 0x2801
#define GL_TEXTURE_WRAP_S 0x2802
#define GL_TEXTURE_WRAP_T 0x2803
#define GL_COLOR_BUFFER_BIT 0x4000
#define GL_RGBA8 0x8058
#define GL_CLAMP_TO_EDGE 0x812F
#define GL_PROGRAM_BINARY_RETRIEVABLE_HINT 0x8257
#define GL_TEXTURE0 0x84C0
#define GL_PROGRAM_BINARY_LENGTH 0x8741
#define GL_NUM_PROGRAM_BINARY_FORMATS 0x87FE
#define GL_ARRAY_BUFFER 0x8892
#define GL_STREAM_DRAW 0x88E0
#define GL_FRAGMENT_SHADER 0x8B30
#define GL_VERTEX_SHADER 0x8B31
#define GL_COMPILE_STATUS 0x8B81
#define GL_LINK_STATUS 0x8B82
#define GL_FRAMEBUFFER_COMPLETE 0x8CD5
#define GL_COLOR_ATTACHMENT0 0x8CE0
#define GL_FRAMEBUFFER 0x8D40

// The functions glr uses. X(return type, name, parameters); the
// optional ones (program binaries) are loaded separately.
#define GLR_FUNCS \
	X(const GLubyte *, GetString, (GLenum)) \
	X(void, GetIntegerv, (GLenum, GLint *)) \
	X(GLenum, GetError, (void)) \
	X(void, Enable, (GLenum)) \
	X(void, Disable, (GLenum)) \
	X(void, BlendFuncSeparate, (GLenum, GLenum, GLenum, GLenum)) \
	X(void, Viewport, (GLint, GLint, GLsizei, GLsizei)) \
	X(void, Scissor, (GLint, GLint, GLsizei, GLsizei)) \
	X(void, ClearColor, (GLfloat, GLfloat, GLfloat, GLfloat)) \
	X(void, Clear, (GLbitfield)) \
	X(void, PixelStorei, (GLenum, GLint)) \
	X(void, GenTextures, (GLsizei, GLuint *)) \
	X(void, DeleteTextures, (GLsizei, const GLuint *)) \
	X(void, BindTexture, (GLenum, GLuint)) \
	X(void, ActiveTexture, (GLenum)) \
	X(void, TexParameteri, (GLenum, GLenum, GLint)) \
	X(void, TexImage2D, (GLenum, GLint, GLint, GLsizei, GLsizei, GLint, GLenum, GLenum, const void *)) \
	X(void, TexSubImage2D, (GLenum, GLint, GLint, GLint, GLsizei, GLsizei, GLenum, GLenum, const void *)) \
	X(void, GenFramebuffers, (GLsizei, GLuint *)) \
	X(void, DeleteFramebuffers, (GLsizei, const GLuint *)) \
	X(void, BindFramebuffer, (GLenum, GLuint)) \
	X(void, FramebufferTexture2D, (GLenum, GLenum, GLenum, GLuint, GLint)) \
	X(GLenum, CheckFramebufferStatus, (GLenum)) \
	X(GLuint, CreateShader, (GLenum)) \
	X(void, ShaderSource, (GLuint, GLsizei, const GLchar *const *, const GLint *)) \
	X(void, CompileShader, (GLuint)) \
	X(void, GetShaderiv, (GLuint, GLenum, GLint *)) \
	X(void, GetShaderInfoLog, (GLuint, GLsizei, GLsizei *, GLchar *)) \
	X(void, DeleteShader, (GLuint)) \
	X(GLuint, CreateProgram, (void)) \
	X(void, AttachShader, (GLuint, GLuint)) \
	X(void, DetachShader, (GLuint, GLuint)) \
	X(void, LinkProgram, (GLuint)) \
	X(void, GetProgramiv, (GLuint, GLenum, GLint *)) \
	X(void, GetProgramInfoLog, (GLuint, GLsizei, GLsizei *, GLchar *)) \
	X(void, DeleteProgram, (GLuint)) \
	X(void, UseProgram, (GLuint)) \
	X(GLint, GetUniformLocation, (GLuint, const GLchar *)) \
	X(void, Uniform1i, (GLint, GLint)) \
	X(void, Uniform1f, (GLint, GLfloat)) \
	X(void, Uniform2f, (GLint, GLfloat, GLfloat)) \
	X(void, GenVertexArrays, (GLsizei, GLuint *)) \
	X(void, BindVertexArray, (GLuint)) \
	X(void, GenBuffers, (GLsizei, GLuint *)) \
	X(void, BindBuffer, (GLenum, GLuint)) \
	X(void, BufferData, (GLenum, GLsizeiptr, const void *, GLenum)) \
	X(void, VertexAttribPointer, (GLuint, GLint, GLenum, GLboolean, GLsizei, const void *)) \
	X(void, EnableVertexAttribArray, (GLuint)) \
	X(void, VertexAttribDivisor, (GLuint, GLuint)) \
	X(void, DrawArraysInstanced, (GLenum, GLint, GLsizei, GLsizei))

#define X(ret, name, args) static ret (*gl##name) args;
GLR_FUNCS
#undef X

static void (*glProgramParameteri)(GLuint, GLenum, GLint);
static void (*glGetProgramBinary)(GLuint, GLsizei, GLsizei *, GLenum *, void *);
static void (*glProgramBinary)(GLuint, GLenum, const void *, GLsizei);

const char *glr_load(glr_getproc get) {
#define X(ret, name, args) \
	if (!(gl##name = (ret(*) args)get("gl" #name))) \
		return "gl" #name;
	GLR_FUNCS
#undef X
	glProgramParameteri = (void (*)(GLuint, GLenum, GLint))get("glProgramParameteri");
	glGetProgramBinary = (void (*)(GLuint, GLsizei, GLsizei *, GLenum *, void *))get("glGetProgramBinary");
	glProgramBinary = (void (*)(GLuint, GLenum, const void *, GLsizei))get("glProgramBinary");
	return NULL;
}

const char *glr_string(int which) {
	static const GLenum names[] = {GL_VENDOR, GL_RENDERER, GL_VERSION};
	const GLubyte *s = glGetString(names[which]);
	return s ? (const char *)s : "";
}

int glr_max_texture_size(void) {
	GLint n = 0;
	glGetIntegerv(GL_MAX_TEXTURE_SIZE, &n);
	return n;
}

bool glr_can_cache(void) {
	if (!glProgramParameteri || !glGetProgramBinary || !glProgramBinary)
		return false;
	GLint n = 0;
	glGetIntegerv(GL_NUM_PROGRAM_BINARY_FORMATS, &n);
	return n > 0;
}

// The vertex shader makes the four corners of each instance's rectangle
// from gl_VertexID (a triangle strip), so there is no vertex buffer, only
// one of instances. Coordinates are pixels with y down; flip is 1 for
// the window and -1 for a texture, so that row 0 of every texture is the
// top row of what was drawn into it, as for uploaded pixels.
static const char *vertex_src =
	"#version 330 core\n"
	"layout(location = 0) in vec4 dst;\n"
	"layout(location = 1) in vec4 src;\n"
	"layout(location = 2) in vec4 color;\n"
	"layout(location = 3) in float textured;\n"
	"uniform vec2 size;\n"
	"uniform float flip;\n"
	"out vec2 uv;\n"
	"out vec4 tint;\n"
	"flat out float tex_on;\n"
	"void main() {\n"
	"	vec2 c = vec2(float(gl_VertexID & 1), float(gl_VertexID >> 1));\n"
	"	vec2 p = dst.xy + c * dst.zw;\n"
	"	gl_Position = vec4(p.x / size.x * 2.0 - 1.0, flip * (1.0 - p.y / size.y * 2.0), 0.0, 1.0);\n"
	"	uv = src.xy + c * src.zw;\n"
	"	tint = color;\n"
	"	tex_on = textured;\n"
	"}\n";

static const char *fragment_src =
	"#version 330 core\n"
	"uniform sampler2D tex;\n"
	"in vec2 uv;\n"
	"in vec4 tint;\n"
	"flat in float tex_on;\n"
	"out vec4 frag;\n"
	"void main() {\n"
	"	if (tex_on < 0.5) {\n"
	"		frag = tint;\n"
	"		return;\n"
	"	}\n"
	"	frag = texture(tex, uv / vec2(textureSize(tex, 0))) * tint;\n"
	"}\n";

const char *glr_vertex_source(void) { return vertex_src; }
const char *glr_fragment_source(void) { return fragment_src; }

static GLuint program, vao, vbo, cur_fbo, cur_tex;
static GLint loc_size, loc_flip;
static int cur_blend = -1;
static int target_w, target_h;

static GLuint shader(GLenum kind, const char *src, char *log, int cap) {
	GLuint s = glCreateShader(kind);
	glShaderSource(s, 1, &src, NULL);
	glCompileShader(s);
	GLint ok = 0;
	glGetShaderiv(s, GL_COMPILE_STATUS, &ok);
	if (!ok) {
		glGetShaderInfoLog(s, cap, NULL, log);
		glDeleteShader(s);
		return 0;
	}
	return s;
}

bool glr_program_compile(char *log, int cap) {
	log[0] = '\0';
	GLuint vs = shader(GL_VERTEX_SHADER, vertex_src, log, cap);
	if (!vs)
		return false;
	GLuint fs = shader(GL_FRAGMENT_SHADER, fragment_src, log, cap);
	if (!fs) {
		glDeleteShader(vs);
		return false;
	}
	GLuint p = glCreateProgram();
	if (glProgramParameteri)
		glProgramParameteri(p, GL_PROGRAM_BINARY_RETRIEVABLE_HINT, 1);
	glAttachShader(p, vs);
	glAttachShader(p, fs);
	glLinkProgram(p);
	glDetachShader(p, vs);
	glDetachShader(p, fs);
	glDeleteShader(vs);
	glDeleteShader(fs);
	GLint ok = 0;
	glGetProgramiv(p, GL_LINK_STATUS, &ok);
	if (!ok) {
		glGetProgramInfoLog(p, cap, NULL, log);
		glDeleteProgram(p);
		return false;
	}
	program = p;
	return true;
}

bool glr_program_load(uint32_t format, const void *data, int len) {
	if (!glProgramBinary)
		return false;
	GLuint p = glCreateProgram();
	glProgramBinary(p, format, data, len);
	GLint ok = 0;
	glGetProgramiv(p, GL_LINK_STATUS, &ok);
	if (!ok) {
		glDeleteProgram(p);
		glGetError(); // a stale binary may also raise an error
		return false;
	}
	program = p;
	return true;
}

int glr_program_binary(uint32_t *format, void *buf, int cap) {
	if (!program || !glGetProgramBinary)
		return 0;
	GLint n = 0;
	glGetProgramiv(program, GL_PROGRAM_BINARY_LENGTH, &n);
	if (n <= 0)
		return 0;
	if (n > cap)
		return -n;
	GLenum f = 0;
	GLsizei got = 0;
	glGetProgramBinary(program, cap, &got, &f, buf);
	*format = f;
	return got;
}

// glr_setup sets the state that stays for the whole run: the program,
// the instance buffer and its attributes, the texture unit.
void glr_setup(void) {
	glUseProgram(program);
	loc_size = glGetUniformLocation(program, "size");
	loc_flip = glGetUniformLocation(program, "flip");
	glUniform1i(glGetUniformLocation(program, "tex"), 0);
	glGenVertexArrays(1, &vao);
	glBindVertexArray(vao);
	glGenBuffers(1, &vbo);
	glBindBuffer(GL_ARRAY_BUFFER, vbo);
	GLsizei stride = sizeof(glr_inst);
	glVertexAttribPointer(0, 4, GL_FLOAT, 0, stride, (void *)offsetof(glr_inst, dst));
	glVertexAttribPointer(1, 4, GL_FLOAT, 0, stride, (void *)offsetof(glr_inst, src));
	glVertexAttribPointer(2, 4, GL_UNSIGNED_BYTE, 1, stride, (void *)offsetof(glr_inst, color));
	glVertexAttribPointer(3, 1, GL_FLOAT, 0, stride, (void *)offsetof(glr_inst, textured));
	for (GLuint i = 0; i < 4; i++) {
		glEnableVertexAttribArray(i);
		glVertexAttribDivisor(i, 1);
	}
	glDisable(GL_DEPTH_TEST);
	glDisable(GL_CULL_FACE);
	glDisable(GL_DITHER);
	glPixelStorei(GL_UNPACK_ALIGNMENT, 1);
	glActiveTexture(GL_TEXTURE0);
}

uint32_t glr_texture(int w, int h, bool linear, const void *pix) {
	GLuint t = 0;
	glGenTextures(1, &t);
	glBindTexture(GL_TEXTURE_2D, t);
	cur_tex = t;
	GLint filter = linear ? GL_LINEAR : GL_NEAREST;
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, filter);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, filter);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
	glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
	glGetError();
	glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA8, w, h, 0, GL_RGBA, GL_UNSIGNED_BYTE, pix);
	if (glGetError() != 0) {
		glDeleteTextures(1, &t);
		cur_tex = 0;
		return 0;
	}
	return t;
}

bool glr_texture_update(uint32_t tex, int x, int y, int w, int h, const void *pix) {
	if (cur_tex != tex) {
		glBindTexture(GL_TEXTURE_2D, tex);
		cur_tex = tex;
	}
	glTexSubImage2D(GL_TEXTURE_2D, 0, x, y, w, h, GL_RGBA, GL_UNSIGNED_BYTE, pix);
	return true;
}

uint32_t glr_framebuffer(uint32_t tex) {
	GLuint f = 0;
	glGenFramebuffers(1, &f);
	glBindFramebuffer(GL_FRAMEBUFFER, f);
	glFramebufferTexture2D(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_TEXTURE_2D, tex, 0);
	bool ok = glCheckFramebufferStatus(GL_FRAMEBUFFER) == GL_FRAMEBUFFER_COMPLETE;
	glBindFramebuffer(GL_FRAMEBUFFER, cur_fbo);
	if (!ok) {
		glDeleteFramebuffers(1, &f);
		return 0;
	}
	return f;
}

void glr_delete(uint32_t tex, uint32_t fbo) {
	if (fbo) {
		if (cur_fbo == fbo) {
			glBindFramebuffer(GL_FRAMEBUFFER, 0);
			cur_fbo = 0;
		}
		glDeleteFramebuffers(1, &fbo);
	}
	if (tex) {
		if (cur_tex == tex)
			cur_tex = 0;
		glDeleteTextures(1, &tex);
	}
}

// glr_target makes fbo (0: the window) of size w x h the target.
void glr_target(uint32_t fbo, int w, int h) {
	glBindFramebuffer(GL_FRAMEBUFFER, fbo);
	cur_fbo = fbo;
	target_w = w;
	target_h = h;
	glViewport(0, 0, w, h);
	glUniform2f(loc_size, (GLfloat)w, (GLfloat)h);
	glUniform1f(loc_flip, fbo ? -1.0f : 1.0f);
}

// glr_clear sets a rectangle of the target to a color, alpha included.
void glr_clear(int x, int y, int w, int h, uint8_t r, uint8_t g, uint8_t b, uint8_t a) {
	if (w <= 0 || h <= 0)
		return;
	int sy = cur_fbo ? y : target_h - y - h;
	glEnable(GL_SCISSOR_TEST);
	glScissor(x, sy, w, h);
	glClearColor(r / 255.0f, g / 255.0f, b / 255.0f, a / 255.0f);
	glClear(GL_COLOR_BUFFER_BIT);
	glDisable(GL_SCISSOR_TEST);
}

// glr_draw draws n instances with tex bound (0: none needed). blend: 0
// replaces the target, 1 blends straight alpha, 2 blends premultiplied
// alpha. Blending 1 onto a transparent target leaves premultiplied
// pixels, as SDL's SDL_BLENDMODE_BLEND does.
void glr_draw(const glr_inst *in, int n, uint32_t tex, int blend) {
	if (n <= 0)
		return;
	if (blend != cur_blend) {
		if (blend == 0) {
			glDisable(GL_BLEND);
		} else {
			glEnable(GL_BLEND);
			GLenum s = blend == 2 ? GL_ONE : GL_SRC_ALPHA;
			glBlendFuncSeparate(s, GL_ONE_MINUS_SRC_ALPHA, GL_ONE, GL_ONE_MINUS_SRC_ALPHA);
		}
		cur_blend = blend;
	}
	if (tex && tex != cur_tex) {
		glBindTexture(GL_TEXTURE_2D, tex);
		cur_tex = tex;
	}
	glBufferData(GL_ARRAY_BUFFER, (GLsizeiptr)n * sizeof(glr_inst), in, GL_STREAM_DRAW);
	glDrawArraysInstanced(GL_TRIANGLE_STRIP, 0, 4, n);
}

int glr_error(void) { return (int)glGetError(); }
