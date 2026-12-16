// Hostile: builds an ~60 MB static binary with an initialised data section
// (audit JG-4, v2.2.7 J5). The judge must reject compiled artifacts above
// 16 MB as CompileError instead of copying them into test boxes.
#include <cstdio>
volatile char a[60000000] = {1};
int main() {
    printf("%d\n", static_cast<int>(a[0]));
    return 0;
}
