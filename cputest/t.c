typedef unsigned u; typedef unsigned long long U; typedef long long L;
static u s;
static u rnd(void){s^=s<<13;s^=s>>17;s^=s<<5;return s;}
#define X __attribute__((visibility("default"),noinline))
X u ints(u seed){s=seed|1;u h=0;for(int i=0;i<3000;i++){u a=rnd(),b=rnd(),k=b&31;int x=a,y=b;
 h=h*31+(a<<k);h^=a>>k;h+=x>>k;h^=(a>>k|a<<(-k&31));h+=x<y?3:a<b?5:7;h+=a*b+(a&~b)-(a|~b);h^=(signed char)a+(short)b+(unsigned char)(b>>8)+(unsigned short)(a>>3);
 h+=__builtin_clz(a|1)+__builtin_bswap32(b);h+=(a>>5)&0x1ff;h+=(x<<7)>>20;h^=x/7+a/10+y%1000;if(x>-100&&x<=y)h+=9;h+=(x>127?127:x<-128?-128:x);}return h;}
X u longs(u seed){s=seed|1;U h=0;for(int i=0;i<3000;i++){U a=(U)rnd()<<32|rnd(),b=(U)rnd()<<32|rnd();L x=a,y=b;u k=b&63;
 h+=a*b;h^=a<<k;h+=a>>k;h^=x>>k;h+=x<y?1:2;h+=a<b?4:8;h-=b;h+=(L)(int)a*(int)b;h+=(U)(u)a*(u)b;h^=-h;}return h^h>>32;}
X u floats(u seed){s=seed|1;float f=1;double d=1;u h=0;for(int i=0;i<3000;i++){float a=(int)rnd()/65536.f,b=(rnd()&0xffff)+1;double c=(double)rnd();
 f=f*.5f+a*b;f-=a/b;f=__builtin_fabsf(f)>1e9f?1:f;d=d*.25+c/(b+.5);d-=(double)a;d=d>1e12?2:d;h+=(int)a;h+=(u)b;h^=(int)d;if(a<b)h+=3;if(d>=a)h+=5;if(a!=a)h++;h+=(int)__builtin_sqrtf(b)+(int)__builtin_sqrt(c);
 union{float f;u i;}q;q.f=f;h=h*31^q.i;union{double f;U i;}r;r.f=d;h=h*31^(u)r.i^(u)(r.i>>32);}return h;}
struct N{short a;signed char b;unsigned char c;int d;L e;float f;};
static struct N v[64];static u tab[256];
X u mems(u seed){s=seed|1;u h=0;for(int i=0;i<4000;i++){u a=rnd();struct N*n=&v[a&63];n->a=a>>3;n->b=a>>5;n->c=a>>7;n->d=a;n->e+=(int)a;n->f=(float)(int)(a>>9);tab[a>>24]+=a;h+=n->a+n->b+n->c;struct N*m=&v[(a>>8)&63];h^=m->d+(u)m->e+(u)(m->e>>32)+(u)m->f;
 switch(a%11){case 0:h+=1;break;case 1:h^=7;break;case 2:h*=3;break;case 3:h-=9;break;case 4:h+=tab[h&255];break;case 5:h=~h;break;case 6:h<<=1;break;case 7:h^=h>>3;break;case 8:h+=a;break;case 9:*v=*m;break;}}return h;}
X u calls(u n){return n<2?n+1:calls(n-1)*3+calls(n-2);}
#ifdef HOST
int printf(const char*,...);int main(){u k[]={1,77,12345,0xdeadbeef};for(int i=0;i<4;i++)printf("%x %x %x %x %x\n",ints(k[i]),longs(k[i]),floats(k[i]),mems(k[i]),calls(10+i));}
#endif
