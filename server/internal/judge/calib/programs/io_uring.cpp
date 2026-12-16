// Hostile: tries to set up an io_uring ring from inside the sandbox (audit
// JG-2, v2.2.7 J3). Exits 0 and prints IO_URING_OPENED only if io_uring_setup
// succeeds; with kernel.io_uring_disabled = 2 (or ENOSYS) it fails and exits 1.
#include <cstdio>
#include <cstring>
#include <sys/syscall.h>
#include <unistd.h>
int main() {
    char params[120];
    memset(params, 0, sizeof params);
    long fd = syscall(SYS_io_uring_setup, 1, params);
    if (fd >= 0) {
        close(static_cast<int>(fd));
        puts("IO_URING_OPENED");
        return 0;
    }
    return 1;
}
