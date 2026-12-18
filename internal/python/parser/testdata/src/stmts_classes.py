class C:
    pass
#---
class C: pass
#---
class C():
    pass
#---
class C(Base):
    pass
#---
class C(Base1, Base2):
    pass
#---
class C(Base, metaclass=Meta):
    pass
#---
class C(*bases, **kwargs):
    pass
#---
class C((x for x in y),):
    pass
#---
@register
class C:
    pass
#---
@a.b
@c()
class C(D):
    """Docstring."""

    x = 1

    def method(self):
        return self.x
#---
class C:
    class Inner:
        pass

    def f(self):
        pass
#---
class C(Generic[T]):
    attr: int = 0

    @property
    def value(self) -> int:
        return self.attr
#---
class C:
    if condition:
        def f(self): pass
    else:
        def f(self): return 1
