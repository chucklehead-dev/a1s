# a1s live-service-fixtures echo handler.
#
# The tiniest possible Lambda for the already-shipped invoke feature's
# live-mutation lane: it echoes the invocation event straight back. The
# invocation IS the test (a1s shows the returned payload); it creates no
# resource to clean up, so the mutation lane needs no per-invoke teardown for
# Lambda. arm64 / python3.13 runtime, no dependencies.


def handler(event, context):
    return {
        "echo": event,
        "function": getattr(context, "function_name", None),
        "source": "a1s-live-service-fixtures",
    }
