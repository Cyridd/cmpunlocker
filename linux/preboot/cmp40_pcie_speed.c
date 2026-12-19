// SPDX-License-Identifier: GPL-2.0-only
/* Request a PCIe link speed transition on one CMP 40HX via the NVIDIA RM
 * ioctl interface (NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED, 0x20801805).
 *
 * Self-contained C11 implementation: requires no external NVIDIA SDK headers.
 * Structure layouts are pinned to the 64-bit Linux RM escape ABI and checked
 * at compile time with _Static_assert.
 */
#define _POSIX_C_SOURCE 200809L

#include <errno.h>
#include <fcntl.h>
#include <stddef.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <time.h>
#include <unistd.h>

#define NV_IOCTL_MAGIC 'F'
#define NV_IOWR(nr, type) _IOWR(NV_IOCTL_MAGIC, nr, type)

#define NV_ESC_RM_FREE 0x29u
#define NV_ESC_RM_CONTROL 0x2au
#define NV_ESC_RM_ALLOC 0x2bu

#define NV01_ROOT_CLIENT 0x00000041u
#define NV01_DEVICE_0 0x00000080u
#define NV20_SUBDEVICE_0 0x00002080u

#define NV0000_CTRL_GPU_MAX_ATTACHED_GPUS 32u
#define NV0000_CTRL_GPU_MAX_PROBED_GPUS 32u
#define NV0000_CTRL_GPU_ATTACH_ALL_PROBED_IDS 0x0000ffffu
#define NV0000_CTRL_GPU_INVALID_ID 0xffffffffu

#define NV0000_CTRL_CMD_GPU_GET_ATTACHED_IDS 0x00000201u
#define NV0000_CTRL_CMD_GPU_GET_ID_INFO 0x00000202u
#define NV0000_CTRL_CMD_GPU_ATTACH_IDS 0x00000215u
#define NV0000_CTRL_CMD_GPU_GET_PCI_INFO 0x0000021bu
#define NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED 0x20801805u

#define NV_ERR_BUSY_RETRY 0x0000000cu
#define NV_ERR_NOT_READY 0x00000053u
#define NV_ERR_NOT_SUPPORTED 0x00000056u
#define NV_ERR_STATE_IN_USE 0x0000005eu

#define DEFAULT_RETRIES 15u
#define MAX_RETRIES 60u
#define DEFAULT_RETRY_DELAY_MS 1000u
#define MAX_RETRY_DELAY_MS 10000u

struct nv_rm_alloc_params {
    uint32_t h_root;
    uint32_t h_parent;
    uint32_t h_object_new;
    uint32_t h_class;
    uint64_t p_alloc_params;
    uint32_t params_size;
    uint32_t status;
};

struct nv_rm_control_params {
    uint32_t h_client;
    uint32_t h_object;
    uint32_t cmd;
    uint32_t flags;
    uint64_t params;
    uint32_t params_size;
    uint32_t status;
};

struct nv_rm_free_params {
    uint32_t h_root;
    uint32_t h_parent;
    uint32_t h_object_old;
    uint32_t status;
};

struct nv_gpu_attach_ids_params {
    uint32_t gpu_ids[NV0000_CTRL_GPU_MAX_PROBED_GPUS];
    uint32_t failed_id;
};

struct nv_gpu_get_attached_ids_params {
    uint32_t gpu_ids[NV0000_CTRL_GPU_MAX_ATTACHED_GPUS];
};

struct nv_gpu_get_id_info_params {
    uint32_t gpu_id;
    uint32_t gpu_flags;
    uint32_t device_instance;
    uint32_t subdevice_instance;
    uint64_t sz_name;
    uint32_t sli_status;
    uint32_t board_id;
    uint32_t gpu_instance;
    int32_t numa_id;
};

struct nv_gpu_get_pci_info_params {
    uint32_t gpu_id;
    uint32_t domain;
    uint16_t bus;
    uint16_t slot;
};

struct nv0080_alloc_params {
    uint32_t device_id;
    uint32_t h_client_share;
    uint32_t h_target_client;
    uint32_t h_target_device;
    uint32_t flags;
    uint32_t reserved0;
    uint64_t va_space_size;
    uint64_t va_start_internal;
    uint64_t va_limit_internal;
    uint32_t va_mode;
    uint32_t reserved1;
};

struct nv2080_alloc_params {
    uint32_t subdevice_id;
};

struct nv2080_set_pcie_speed_params {
    uint32_t bus_speed;
};

_Static_assert(sizeof(struct nv_rm_alloc_params) == 32, "NVOS21 size");
_Static_assert(offsetof(struct nv_rm_alloc_params, p_alloc_params) == 16, "NVOS21 pAllocParms");
_Static_assert(offsetof(struct nv_rm_alloc_params, status) == 28, "NVOS21 status");
_Static_assert(sizeof(struct nv_rm_control_params) == 32, "NVOS54 size");
_Static_assert(offsetof(struct nv_rm_control_params, params) == 16, "NVOS54 params");
_Static_assert(offsetof(struct nv_rm_control_params, status) == 28, "NVOS54 status");
_Static_assert(sizeof(struct nv_rm_free_params) == 16, "NVOS00 size");
_Static_assert(sizeof(struct nv_gpu_attach_ids_params) == 132, "ATTACH_IDS size");
_Static_assert(sizeof(struct nv_gpu_get_attached_ids_params) == 128, "GET_ATTACHED_IDS size");
_Static_assert(sizeof(struct nv_gpu_get_id_info_params) == 40, "GET_ID_INFO size");
_Static_assert(offsetof(struct nv_gpu_get_id_info_params, device_instance) == 8, "deviceInstance");
_Static_assert(offsetof(struct nv_gpu_get_id_info_params, subdevice_instance) == 12, "subDeviceInstance");
_Static_assert(sizeof(struct nv_gpu_get_pci_info_params) == 12, "GET_PCI_INFO size");
_Static_assert(sizeof(struct nv0080_alloc_params) == 56, "NV0080 size");
_Static_assert(sizeof(struct nv2080_alloc_params) == 4, "NV2080 size");
_Static_assert(sizeof(struct nv2080_set_pcie_speed_params) == 4, "SET_PCIE_SPEED size");

static void usage(const char *prog)
{
    fprintf(stderr,
            "Usage: %s --gpu 0000:01:00.0 [--retries N] [--retry-delay-ms MS] [speed ...]\n"
            "  speed: 1=Gen1 (2.5 GT/s), 2=Gen2 (5.0 GT/s), 3=Gen3 (8.0 GT/s)\n"
            "  default sequence when omitted: 2 3\n"
            "  retries transient RM init statuses (0x56/0x53/0x0c/0x5e), default %u x %u ms\n",
            prog, DEFAULT_RETRIES, DEFAULT_RETRY_DELAY_MS);
}

static int is_transient_rm_status(uint32_t st)
{
    return st == NV_ERR_NOT_SUPPORTED || st == NV_ERR_NOT_READY ||
           st == NV_ERR_BUSY_RETRY || st == NV_ERR_STATE_IN_USE;
}

static int parse_bdf(const char *s, uint32_t *domain, uint16_t *bus, uint16_t *slot)
{
    unsigned int d = 0, b = 0, sl = 0, fn = 0;
    int n = 0;

    if (!s || strlen(s) != 12)
        return -1;
    if (sscanf(s, "%4x:%2x:%2x.%1x%n", &d, &b, &sl, &fn, &n) != 4 || n != 12)
        return -1;
    if (fn > 7u || sl > 0x1fu || b > 0xffu)
        return -1;
    for (size_t i = 0; i < 12; i++) {
        if (s[i] >= 'A' && s[i] <= 'F')
            return -1;
    }
    *domain = (uint32_t)d;
    *bus = (uint16_t)b;
    *slot = (uint16_t)sl;
    return 0;
}

static int rm_alloc(int fd, uint32_t h_root, uint32_t h_parent, uint32_t h_obj,
                    uint32_t h_class, void *params, uint32_t size, uint32_t *out_obj)
{
    struct nv_rm_alloc_params p;

    memset(&p, 0, sizeof(p));
    p.h_root = h_root;
    p.h_parent = h_parent;
    p.h_object_new = h_obj;
    p.h_class = h_class;
    p.p_alloc_params = (uint64_t)(uintptr_t)params;
    p.params_size = size;
    if (ioctl(fd, NV_IOWR(NV_ESC_RM_ALLOC, struct nv_rm_alloc_params), &p) < 0) {
        fprintf(stderr, "cmp40_pcie_speed: ioctl RM_ALLOC(0x%x) failed: %s\n",
                h_class, strerror(errno));
        return -1;
    }
    if (p.status != 0) {
        fprintf(stderr, "cmp40_pcie_speed: RM_ALLOC(0x%x) returned status=0x%x\n",
                h_class, p.status);
        return -1;
    }
    if (out_obj)
        *out_obj = p.h_object_new;
    return 0;
}

static uint32_t rm_ctrl(int fd, uint32_t h_client, uint32_t h_obj, uint32_t cmd,
                        void *params, uint32_t size)
{
    struct nv_rm_control_params p;

    memset(&p, 0, sizeof(p));
    p.h_client = h_client;
    p.h_object = h_obj;
    p.cmd = cmd;
    p.params = (uint64_t)(uintptr_t)params;
    p.params_size = size;
    if (ioctl(fd, NV_IOWR(NV_ESC_RM_CONTROL, struct nv_rm_control_params), &p) < 0) {
        fprintf(stderr, "cmp40_pcie_speed: ioctl RM_CONTROL(0x%x) failed: %s\n",
                cmd, strerror(errno));
        return 0xffffffffu;
    }
    return p.status;
}

static void rm_free(int fd, uint32_t h_root, uint32_t h_parent, uint32_t h_obj)
{
    struct nv_rm_free_params p;

    memset(&p, 0, sizeof(p));
    p.h_root = h_root;
    p.h_parent = h_parent;
    p.h_object_old = h_obj;
    (void)ioctl(fd, NV_IOWR(NV_ESC_RM_FREE, struct nv_rm_free_params), &p);
}

static void sleep_ms(unsigned int ms)
{
    struct timespec ts;

    ts.tv_sec = (time_t)(ms / 1000u);
    ts.tv_nsec = (long)((ms % 1000u) * 1000000ul);
    nanosleep(&ts, NULL);
}

int main(int argc, char **argv)
{
    const char *gpu_arg = NULL;
    uint32_t speeds[8];
    size_t n_speeds = 0;
    unsigned int retries = DEFAULT_RETRIES;
    unsigned int retry_delay_ms = DEFAULT_RETRY_DELAY_MS;
    uint32_t target_domain = 0;
    uint16_t target_bus = 0, target_slot = 0;
    int ctl_fd = -1, dev_fd = -1, rc = 1;
    uint32_t h_client = 0;
    const uint32_t h_dev = 0x10000001u, h_subdev = 0x20000001u;
    struct nv_gpu_attach_ids_params attach;
    struct nv_gpu_get_attached_ids_params attached;
    struct nv_gpu_get_id_info_params idinfo;
    struct nv0080_alloc_params devp;
    struct nv2080_alloc_params subp;
    uint32_t matched_gpu_id = NV0000_CTRL_GPU_INVALID_ID;
    uint32_t st;
    char dev_path[64];

    for (int i = 1; i < argc; i++) {
        if (!strcmp(argv[i], "-h") || !strcmp(argv[i], "--help")) {
            usage(argv[0]);
            return 0;
        }
        if (!strcmp(argv[i], "--gpu")) {
            if (i + 1 >= argc) {
                usage(argv[0]);
                return 2;
            }
            gpu_arg = argv[++i];
            continue;
        }
        if (!strcmp(argv[i], "--retries")) {
            char *end = NULL;
            unsigned long v;

            if (i + 1 >= argc) {
                usage(argv[0]);
                return 2;
            }
            v = strtoul(argv[++i], &end, 10);
            if (!end || *end != '\0' || v > MAX_RETRIES) {
                fprintf(stderr, "cmp40_pcie_speed: invalid --retries value (0..%u)\n",
                        MAX_RETRIES);
                return 2;
            }
            retries = (unsigned int)v;
            continue;
        }
        if (!strcmp(argv[i], "--retry-delay-ms")) {
            char *end = NULL;
            unsigned long v;

            if (i + 1 >= argc) {
                usage(argv[0]);
                return 2;
            }
            v = strtoul(argv[++i], &end, 10);
            if (!end || *end != '\0' || v == 0 || v > MAX_RETRY_DELAY_MS) {
                fprintf(stderr, "cmp40_pcie_speed: invalid --retry-delay-ms value (1..%u)\n",
                        MAX_RETRY_DELAY_MS);
                return 2;
            }
            retry_delay_ms = (unsigned int)v;
            continue;
        }
        if (argv[i][0] == '-') {
            fprintf(stderr, "cmp40_pcie_speed: unknown option: %s\n", argv[i]);
            usage(argv[0]);
            return 2;
        }
        if (n_speeds >= sizeof(speeds) / sizeof(speeds[0])) {
            fprintf(stderr, "cmp40_pcie_speed: too many speed arguments\n");
            return 2;
        }
        char *end = NULL;
        unsigned long v = strtoul(argv[i], &end, 10);
        if (!end || *end != '\0' || v < 1ul || v > 3ul) {
            fprintf(stderr, "cmp40_pcie_speed: invalid speed '%s' (expected 1, 2 or 3)\n",
                    argv[i]);
            return 2;
        }
        speeds[n_speeds++] = (uint32_t)v;
    }

    if (!gpu_arg || parse_bdf(gpu_arg, &target_domain, &target_bus, &target_slot) != 0) {
        fprintf(stderr, "cmp40_pcie_speed: specify an exact lowercase PCI address with --gpu\n");
        usage(argv[0]);
        return 2;
    }
    if (n_speeds == 0) {
        speeds[0] = 2u;
        speeds[1] = 3u;
        n_speeds = 2;
    }

    ctl_fd = open("/dev/nvidiactl", O_RDWR);
    if (ctl_fd < 0) {
        fprintf(stderr, "cmp40_pcie_speed: open /dev/nvidiactl failed: %s\n",
                strerror(errno));
        return 1;
    }
    if (rm_alloc(ctl_fd, 0, 0, 0, NV01_ROOT_CLIENT, NULL, 0, &h_client) < 0)
        goto cleanup;

    memset(&attach, 0, sizeof(attach));
    attach.gpu_ids[0] = NV0000_CTRL_GPU_ATTACH_ALL_PROBED_IDS;
    attach.gpu_ids[1] = NV0000_CTRL_GPU_INVALID_ID;
    st = rm_ctrl(ctl_fd, h_client, h_client, NV0000_CTRL_CMD_GPU_ATTACH_IDS,
                 &attach, (uint32_t)sizeof(attach));
    if (st != 0) {
        fprintf(stderr, "cmp40_pcie_speed: GPU_ATTACH_IDS failed: status=0x%x\n", st);
        goto cleanup;
    }

    memset(&attached, 0, sizeof(attached));
    st = rm_ctrl(ctl_fd, h_client, h_client, NV0000_CTRL_CMD_GPU_GET_ATTACHED_IDS,
                 &attached, (uint32_t)sizeof(attached));
    if (st != 0) {
        fprintf(stderr, "cmp40_pcie_speed: GPU_GET_ATTACHED_IDS failed: status=0x%x\n", st);
        goto cleanup;
    }

    for (size_t i = 0; i < NV0000_CTRL_GPU_MAX_ATTACHED_GPUS; i++) {
        struct nv_gpu_get_pci_info_params pci;
        uint32_t id = attached.gpu_ids[i];

        if (id == NV0000_CTRL_GPU_INVALID_ID)
            break;
        memset(&pci, 0, sizeof(pci));
        pci.gpu_id = id;
        st = rm_ctrl(ctl_fd, h_client, h_client, NV0000_CTRL_CMD_GPU_GET_PCI_INFO,
                     &pci, (uint32_t)sizeof(pci));
        if (st != 0)
            continue;
        if (pci.domain == target_domain && pci.bus == target_bus && pci.slot == target_slot) {
            matched_gpu_id = id;
            break;
        }
    }
    if (matched_gpu_id == NV0000_CTRL_GPU_INVALID_ID) {
        fprintf(stderr, "cmp40_pcie_speed: target GPU %s not found in attached NVIDIA GPUs\n",
                gpu_arg);
        goto cleanup;
    }

    memset(&idinfo, 0, sizeof(idinfo));
    idinfo.gpu_id = matched_gpu_id;
    st = rm_ctrl(ctl_fd, h_client, h_client, NV0000_CTRL_CMD_GPU_GET_ID_INFO,
                 &idinfo, (uint32_t)sizeof(idinfo));
    if (st != 0) {
        fprintf(stderr, "cmp40_pcie_speed: GPU_GET_ID_INFO failed: status=0x%x\n", st);
        goto cleanup;
    }

    snprintf(dev_path, sizeof(dev_path), "/dev/nvidia%u", idinfo.device_instance);
    dev_fd = open(dev_path, O_RDWR);
    if (dev_fd < 0) {
        fprintf(stderr, "cmp40_pcie_speed: open %s failed: %s\n", dev_path, strerror(errno));
        goto cleanup;
    }

    memset(&devp, 0, sizeof(devp));
    devp.device_id = idinfo.device_instance;
    devp.h_client_share = h_client;
    if (rm_alloc(ctl_fd, h_client, h_client, h_dev, NV01_DEVICE_0,
                 &devp, (uint32_t)sizeof(devp), NULL) < 0)
        goto cleanup;

    memset(&subp, 0, sizeof(subp));
    subp.subdevice_id = idinfo.subdevice_instance;
    if (rm_alloc(ctl_fd, h_client, h_dev, h_subdev, NV20_SUBDEVICE_0,
                 &subp, (uint32_t)sizeof(subp), NULL) < 0)
        goto cleanup;

    for (size_t i = 0; i < n_speeds; i++) {
        struct nv2080_set_pcie_speed_params sp;
        unsigned int attempt = 0;

        sp.bus_speed = speeds[i];
        for (;;) {
            st = rm_ctrl(ctl_fd, h_client, h_subdev, NV2080_CTRL_CMD_BUS_SET_PCIE_SPEED,
                         &sp, (uint32_t)sizeof(sp));
            if (st == 0 || attempt >= retries || !is_transient_rm_status(st))
                break;
            attempt++;
            fprintf(stderr,
                    "cmp40_pcie_speed: SET_PCIE_SPEED(%u) transient status=0x%x; retry %u/%u in %u ms\n",
                    sp.bus_speed, st, attempt, retries, retry_delay_ms);
            sleep_ms(retry_delay_ms);
        }
        printf("gpu=%s gpu_id=0x%x speed=%u status=0x%x\n",
               gpu_arg, matched_gpu_id, sp.bus_speed, st);
        if (st != 0) {
            fprintf(stderr, "cmp40_pcie_speed: SET_PCIE_SPEED(%u) failed: status=0x%x\n",
                    sp.bus_speed, st);
            goto cleanup;
        }
        if (i + 1 < n_speeds)
            sleep_ms(200);
    }

    rc = 0;
cleanup:
    if (h_client) {
        rm_free(ctl_fd, h_client, h_dev, h_subdev);
        rm_free(ctl_fd, h_client, h_client, h_dev);
        rm_free(ctl_fd, h_client, h_client, h_client);
    }
    if (dev_fd >= 0)
        close(dev_fd);
    if (ctl_fd >= 0)
        close(ctl_fd);
    return rc;
}
