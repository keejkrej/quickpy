type X = int
#---
type X = int | str
#---
type Alias = list[dict[str, int]]
#---
type X[T] = list[T]
#---
type X[T, U] = dict[T, U]
#---
type X[T,] = T
#---
type X[T: int] = T
#---
type X[T: (int, str)] = T
#---
type X[*Ts] = tuple[*Ts]
#---
type X[**P] = Callable[P, int]
#---
type X[T, *Ts, **P] = tuple[T, *Ts, P]
#---
type X[T = int] = T
#---
type X[T: int = bool] = T
#---
type X[*Ts = *tuple[int, ...]] = tuple[*Ts]
#---
type X[*Ts = int] = Ts
#---
type X[**P = [int, str]] = P
#---
type X[T = int, *Ts = *tuple[str], **P = []] = T
#---
def f[T](x: T) -> T:
    return x
#---
def f[T: Hashable, *Ts, **P](x: T, *args: *Ts) -> T: pass
#---
def f[T = int]() -> T: pass
#---
async def f[T](x: T) -> T:
    return x
#---
class C[T]:
    pass
#---
class C[T: int, *Ts, **P](Base[T], metaclass=M):
    pass
#---
class C[T = str]:
    x: T
#---
@decorator
class C[*Ts = *tuple[int]]:
    pass
#---
type = 1
#---
type(x)
#---
type = type(x)
#---
type[int]
#---
type[int] = 1
