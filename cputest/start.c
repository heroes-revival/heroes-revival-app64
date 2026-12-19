int main(void);void exit(int);
__attribute__((naked,used))void _start(void){__asm__("mov x0,sp\nand sp,x0,#-16\nbl main\nbl exit");}
