// SPDX-License-Identifier: MIT
/*
 * CMP 40HX userspace LD_PRELOAD shim for the Vulkan pipeline-bind throttle.
 *
 * Clears response byte 1 of NVIDIA RM control command 0x20810107 when the
 * kernel driver reports the stock CMP throttle state (01 01) on a system with
 * a CMP 40HX (10de:1f0b). Works across driver releases without modifying
 * libnvidia-glcore.so or requiring NVIDIA kernel headers.
 */
#define _GNU_SOURCE
#include <dirent.h>
#include <dlfcn.h>
#include <errno.h>
#include <fcntl.h>
#include <stdarg.h>
#include <stddef.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/stat.h>
#include <sys/sysmacros.h>
#include <unistd.h>

#if !defined(__linux__) || (!defined(__x86_64__) && !defined(__i386__))
#error "cmp40_rm_pipeline_shim supports only Linux x86_64 and i386"
#endif

#define CMP40_NV_IOCTL_MAGIC       'F'
#define CMP40_NV_ESC_RM_CONTROL    0x2AU
#define CMP40_NV_MAJOR_DEV         195U
#define CMP40_RM_CMD_POLICY        0x20810107U

struct cmp40_nvos54_params {
    uint32_t hClient;
    uint32_t hObject;
    uint32_t cmd;
    uint32_t flags;
    uint64_t params __attribute__((aligned(8)));
    uint32_t paramsSize;
    uint32_t status;
};

_Static_assert(sizeof(struct cmp40_nvos54_params) == 32,
               "unexpected NVOS54_PARAMETERS size");
_Static_assert(offsetof(struct cmp40_nvos54_params, params) == 16,
               "unexpected NVOS54_PARAMETERS params offset");

typedef int (*ioctl_fn_t)(int, unsigned long, ...);

static ioctl_fn_t real_ioctl_fn = NULL;
static int cmp40_present_cache = -1; /* -1 = unknown, 0 = absent, 1 = present */

static ioctl_fn_t resolve_real_ioctl(void)
{
    ioctl_fn_t fn = __atomic_load_n(&real_ioctl_fn, __ATOMIC_ACQUIRE);
    if (fn != NULL)
        return fn;

    union {
        void *obj;
        ioctl_fn_t fn;
    } sym;
    sym.obj = dlsym(RTLD_NEXT, "ioctl");
    if (sym.fn != NULL)
        __atomic_store_n(&real_ioctl_fn, sym.fn, __ATOMIC_RELEASE);
    return sym.fn;
}

static int read_small_hex_file(const char *path, char *buf, size_t size)
{
    int fd = open(path, O_RDONLY | O_CLOEXEC);
    if (fd < 0)
        return -1;
    ssize_t n = read(fd, buf, size - 1);
    close(fd);
    if (n <= 0)
        return -1;
    buf[n] = '\0';
    return 0;
}

static int detect_cmp40_pci(void)
{
    const char *force = getenv("CMP40_RM_SHIM_FORCE");
    if (force && strcmp(force, "1") == 0)
        return 1;

    int cached = __atomic_load_n(&cmp40_present_cache, __ATOMIC_ACQUIRE);
    if (cached >= 0)
        return cached;

    int found = 0;
    DIR *dir = opendir("/sys/bus/pci/devices");
    if (dir != NULL) {
        struct dirent *ent;
        char path[512];
        char vendor[32];
        char device[32];
        while ((ent = readdir(dir)) != NULL) {
            if (ent->d_name[0] == '.')
                continue;
            int n1 = snprintf(path, sizeof(path), "/sys/bus/pci/devices/%s/vendor", ent->d_name);
            if (n1 <= 0 || (size_t)n1 >= sizeof(path))
                continue;
            if (read_small_hex_file(path, vendor, sizeof(vendor)) != 0 ||
                strncmp(vendor, "0x10de", 6) != 0)
                continue;
            int n2 = snprintf(path, sizeof(path), "/sys/bus/pci/devices/%s/device", ent->d_name);
            if (n2 <= 0 || (size_t)n2 >= sizeof(path))
                continue;
            if (read_small_hex_file(path, device, sizeof(device)) == 0 &&
                strncmp(device, "0x1f0b", 6) == 0) {
                found = 1;
                break;
            }
        }
        closedir(dir);
    }

    __atomic_store_n(&cmp40_present_cache, found, __ATOMIC_RELEASE);
    return found;
}

static int is_nvidia_char_fd(int fd)
{
    struct stat st;
    if (fstat(fd, &st) != 0)
        return 0;
    return S_ISCHR(st.st_mode) && major(st.st_rdev) == CMP40_NV_MAJOR_DEV;
}

int ioctl(int fd, unsigned long request, ...)
{
    ioctl_fn_t next_ioctl = resolve_real_ioctl();
    va_list args;
    va_start(args, request);
    void *arg = va_arg(args, void *);
    va_end(args);

    if (next_ioctl == NULL) {
        errno = ENOSYS;
        return -1;
    }

    int result = next_ioctl(fd, request, arg);
    if (result != 0 || arg == NULL ||
        _IOC_TYPE(request) != CMP40_NV_IOCTL_MAGIC ||
        _IOC_NR(request) != CMP40_NV_ESC_RM_CONTROL ||
        _IOC_SIZE(request) != sizeof(struct cmp40_nvos54_params)) {
        return result;
    }

    int saved_errno = errno;
    const struct cmp40_nvos54_params *control = (const struct cmp40_nvos54_params *)arg;
    if (control->cmd == CMP40_RM_CMD_POLICY &&
        control->status == 0 &&
        control->paramsSize == 2 &&
        control->params != 0 &&
        control->params <= (uint64_t)(uintptr_t)-1 &&
        is_nvidia_char_fd(fd)) {
        const char *disable = getenv("CMP40_RM_SHIM_DISABLE");
        if ((!disable || strcmp(disable, "1") != 0) && detect_cmp40_pci()) {
            uint8_t *response = (uint8_t *)(uintptr_t)control->params;
            if (response[0] == 1 && response[1] == 1) {
                response[1] = 0;
                const char *log_env = getenv("CMP40_RM_SHIM_LOG");
                if (log_env && strcmp(log_env, "1") == 0) {
                    static const char msg[] =
                        "CMP40_RM_SHIM: command=20810107 response=01 01 -> 01 00\n";
                    ssize_t ignored = write(STDERR_FILENO, msg, sizeof(msg) - 1);
                    (void)ignored;
                }
            }
        }
    }

    errno = saved_errno;
    return result;
}
