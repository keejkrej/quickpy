import os
#---
import os.path
#---
import os, sys
#---
import os.path as osp
#---
import a.b.c as abc, d, e.f as ef
#---
from os import path
#---
from os import path, sep
#---
from os.path import join as j, split
#---
from . import sibling
#---
from .. import parent
#---
from .mod import name
#---
from ...pkg.mod import name as alias
#---
from . import a, b
#---
from a import *
#---
from .a import *
#---
from a import (b)
#---
from a import (b, c)
#---
from a import (
    b,
    c as d,
)
#---
from a.b import (x,)
#---
from __future__ import annotations
