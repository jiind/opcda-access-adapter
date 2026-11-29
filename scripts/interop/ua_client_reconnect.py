"""Check asyncua transport recovery against a loopback DA fixture."""

import argparse
import asyncio
import logging
import math
import platform
from importlib.metadata import version
from urllib.parse import urlsplit

from asyncua import Client, ua


class ValidationError(RuntimeError):
    pass


class Notifications:
    def __init__(self):
        self.received = asyncio.Queue()

    def datachange_notification(self, _node, _value, data):
        self.received.put_nowait(data.monitored_item.Value)

    async def expect(self, expected, stage):
        try:
            async with asyncio.timeout(10):
                while True:
                    data = await self.received.get()
                    if read_float(data, stage) == expected:
                        return
        except TimeoutError:
            raise ValidationError(f"{stage} notification timed out") from None


def read_float(data, stage):
    if (data.StatusCode is None or not data.StatusCode.is_good()
            or data.Value is None or data.Value.VariantType != ua.VariantType.Float
            or not isinstance(data.Value.Value, float) or not math.isfinite(data.Value.Value)
            or data.SourceTimestamp is None):
        raise ValidationError(f"{stage} did not carry a Good Float and a source timestamp")
    return data.Value.Value


def float_value(value):
    return ua.DataValue(ua.Variant(value, ua.VariantType.Float))


async def verify(endpoint, namespace_uri, item_id):
    client = Client(endpoint, timeout=4, watchdog_intervall=1)
    disconnected = asyncio.Event()
    notifications = Notifications()

    async def connection_lost(_error):
        disconnected.set()

    client.connection_lost_callback = connection_lost
    try:
        await client.connect(auto_reconnect=True, reconnect_max_delay=1)
        namespace = await client.get_namespace_index(namespace_uri)
        item = client.get_node(ua.NodeId(f"item:{item_id}", namespace))
        original = read_float(await item.read_data_value(), "initial Read")
        subscription = await client.create_subscription(250, notifications)
        await subscription.subscribe_data_change(item)
        await notifications.expect(original, "initial")

        original_id = subscription.subscription_id
        original_token = client.uaclient.session.authentication_token
        original_protocol = client.uaclient.protocol
        if original_protocol is None or original_protocol.transport is None:
            raise ValidationError("the original client socket was unavailable")

        # Close this test client's socket and leave recovery to the SDK.
        original_protocol.transport.close()
        await disconnected.wait()
        while subscription.subscription_id in (None, original_id):
            await asyncio.sleep(0.02)
        await notifications.expect(original, "recreated subscription")

        if client.uaclient.protocol is original_protocol:
            raise ValidationError("the client did not open a replacement connection")
        if client.uaclient.session.authentication_token != original_token:
            raise ValidationError("the client did not reuse its session")
        if read_float(await item.read_data_value(), "reconnected Read") != original:
            raise ValidationError("the reconnected Read changed the fixture value")

        changed = 1.75 if original != 1.75 else 2.75
        try:
            await item.write_value(float_value(changed))
            await notifications.expect(changed, "changed")
        finally:
            await item.write_value(float_value(original))
        await notifications.expect(original, "restored")
        if read_float(await item.read_data_value(), "restored Read") != original:
            raise ValidationError("the fixture value was not restored")

        deleted = await client.uaclient.delete_subscriptions([original_id, subscription.subscription_id])
        if len(deleted) != 2 or deleted[0].value != ua.StatusCodes.BadSubscriptionIdInvalid or not deleted[1].is_good():
            raise ValidationError("subscription cleanup did not match the recreated state")
    finally:
        await client.disconnect()


async def run(args):
    async with asyncio.timeout(35):
        await verify(args.endpoint, args.namespace_uri, args.item_id)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("endpoint")
    parser.add_argument("--namespace-uri", required=True)
    parser.add_argument("--item-id", required=True)
    args = parser.parse_args()
    try:
        endpoint = urlsplit(args.endpoint)
        port = endpoint.port
        valid = endpoint.scheme == "opc.tcp" and bool(port) and endpoint.netloc == f"127.0.0.1:{port}"
    except ValueError:
        valid = False
    if not valid:
        parser.error("the fixture requires an IPv4 loopback OPC UA endpoint with a port")

    client_logger = logging.getLogger("asyncua")
    client_logger.addHandler(logging.NullHandler())
    client_logger.propagate = False
    try:
        asyncio.run(run(args))
    except ValidationError as error:
        parser.exit(1, f"OPCUA_ASYNCUA_RECONNECT_FAIL {error}\n")
    except Exception as error:
        parser.exit(1, f"OPCUA_ASYNCUA_RECONNECT_FAIL {type(error).__name__}\n")

    print(f"OPCUA_ASYNCUA_RECONNECT_PASS asyncua={version('asyncua')} python={platform.python_version()} "
          "sameSession=true recreated=true changed=true restored=true deleted=true valuesLogged=false")


if __name__ == "__main__":
    main()
