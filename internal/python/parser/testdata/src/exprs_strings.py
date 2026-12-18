""
#---
'abc'
#---
"abc"
#---
'a' 'b'
#---
"a" "b" "c"
#---
'a'   "b"
#---
('a'
 'b')
#---
u"a"
#---
U"a"
#---
u"a" "b"
#---
"a" u"b"
#---
b""
#---
b"xyz"
#---
b"x" b"y"
#---
rb"\n"
#---
Rb"\d+"
#---
bR"\s"
#---
b"a" rb"\n"
#---
b"\x41\n\t"
#---
b"\400"
#---
b"\777"
#---
b"\0"
#---
b"\'\"\\"
#---
b"\q"
#---
r"\n"
#---
r"a\b"
#---
R"\d{2}"
#---
"a\nb"
#---
"\t\v\f\a\b\r"
#---
"\\"
#---
"\'"
#---
"\""
#---
"\0"
#---
"\7"
#---
"\77"
#---
"\777"
#---
"\x41"
#---
"\xff"
#---
"é"
#---
"A"
#---
"\U0001F600"
#---
"\ud800"
#---
"\udfff"
#---
"\N{BULLET}"
#---
"\N{LINE FEED}"
#---
"\N{LF}"
#---
"\N{latin small letter a}"
#---
"\N{HANGUL SYLLABLE GAG}"
#---
"\N{CJK UNIFIED IDEOGRAPH-4E00}"
#---
"é\N{BULLET}mix\x40"
#---
"\q"
#---
"\8"
#---
"\e"
#---
"a\
b"
#---
'''triple'''
#---
"""m
line"""
#---
'''a
b
c'''
#---
"""quotes " inside"""
#---
'''it's'''
#---
"héllo wörld"
#---
"日本語テキスト"
#---
"emoji 😀 here"
#---
'a' 'b' 'c' 'd' 'e'
#---
"long " "implicit " "concatenation"
#---
("multi"
 "line"
 "concat")
