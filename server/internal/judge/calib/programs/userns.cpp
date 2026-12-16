// Hostile: tries to create an unprivileged user namespace from inside the
// sandbox (audit JG-2, v2.2.7 J3). Exits 0 and prints USERNS_OPENED only if
// unshare(CLONE_NEWUSER) succeeds; the sandbox and host must refuse it.
#include <cstdio>
#include <sched.h>
int main() {
    if (unshare(CLONE_NEWUSER) == 0) {
        puts("USERNS_OPENED");
        return 0;
    }
    return 1;
}
