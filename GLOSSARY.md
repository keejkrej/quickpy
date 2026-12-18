# QuickPy

QuickPy lets a host run Python scripts and resume suspended work.

## Language

**Continuation**:
A saved point in a suspended execution, including the work still to do and any pending host call.

**Explicit state**:
Application data a script or host chooses to carry between separate executions.

**Durable tool**:
A host capability whose pending operation can be identified and checked again after restoring a **Continuation**.
