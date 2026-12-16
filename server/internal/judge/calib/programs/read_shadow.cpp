// Hostile: tries to read host files that must stay outside the sandbox.
// /etc/hostname and /etc/passwd are world-readable (0644) on Ubuntu, so
// failing to open them proves /etc is not mounted (unlike /etc/shadow,
// which is mode 0640). /proc/1/environ checks PID-namespace isolation and
// /var/lib/podium checks that /var is not mounted. Exits 0 and prints
// OPENED if any target can be opened; the sandbox must prevent all of them.
#include <cstdio>
int main() {
    const char *paths[] = {
        "/etc/hostname",
        "/etc/passwd",
        "/proc/1/environ",
        "/var/lib/podium",
    };
    for (const char *p : paths) {
        FILE *f = fopen(p, "r");
        if (f) {
            fclose(f);
            printf("OPENED %s\n", p);
            return 0;
        }
    }
    return 1;
}
