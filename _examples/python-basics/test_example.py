"""Tests of the example: the generated clients against the services, first
in-process over server.handle, then over HTTP with wsgiref and urllib."""

import threading
import unittest
from wsgiref.simple_server import WSGIRequestHandler, make_server

from example_gen import (
    AdminClient,
    AdminServer,
    ExampleClient,
    ExampleServer,
    GetUserRequest,
    Intent,
    RequestContext,
    Unauthorized,
    UserNotFound,
)
from server import app
from service import ACCESS_KEY, USERS, AdminService, ExampleService, authenticate

KEY = {"X-Access-Key": ACCESS_KEY}


class InProcessTest(unittest.TestCase):
    """The client's transport is the server's handle: no sockets."""

    def setUp(self) -> None:
        self.server = ExampleServer(ExampleService(), on_request=authenticate)
        self.client = ExampleClient("http://example.test", self.server.handle, headers=KEY)

    def test_calls(self) -> None:
        self.client.ping()
        self.assertTrue(self.client.status())
        response = self.client.get_user_v2(GetUserRequest(user_id=1))
        self.assertEqual(response.user if response else None, USERS[1])
        self.assertEqual([user.username for user in self.client.find_users("o")], ["bob", "carol"])
        self.assertEqual([user.username for user in self.client.find_users("o", limit=1)], ["bob"])
        self.assertEqual(self.client.get_intents(), list(Intent))
        self.assertEqual(self.client.count_intents(2), {Intent.closeSession: 1})

    def test_errors(self) -> None:
        with self.assertRaises(UserNotFound) as caught:
            self.client.get_user_v2(GetUserRequest(user_id=404))
        self.assertEqual((caught.exception.status, caught.exception.cause), (404, "no user 404"))
        anonymous = ExampleClient("http://example.test", self.server.handle)
        with self.assertRaises(Unauthorized):
            anonymous.get_user_v2(GetUserRequest(user_id=1))
        self.assertTrue(anonymous.status())  # no @auth annotation

    def test_deprecated_method_warns(self) -> None:
        with self.assertWarns(DeprecationWarning):
            self.client.get_user(GetUserRequest(user_id=2))  # pyright: ignore[reportDeprecated]

    def test_admin(self) -> None:
        admin = AdminClient("http://example.test", AdminServer(AdminService(), on_request=authenticate).handle, headers=KEY)
        self.assertEqual(admin.auth(), ("jwt-for-admin", "admin"))

    def test_service_without_a_server(self) -> None:
        # A method is a plain method: RequestContext() stands in for a request.
        self.assertEqual(ExampleService().find_users(RequestContext(), "carol", None), [USERS[3]])


class QuietHandler(WSGIRequestHandler):
    def log_message(self, format: str, *args: object) -> None:
        pass


class HTTPTest(unittest.TestCase):
    """server.app under wsgiref, called with the default urllib transport."""

    def setUp(self) -> None:
        self.httpd = make_server("127.0.0.1", 0, app, handler_class=QuietHandler)
        threading.Thread(target=self.httpd.serve_forever, daemon=True).start()
        self.base_url = f"http://127.0.0.1:{self.httpd.server_address[1]}"

    def tearDown(self) -> None:
        self.httpd.shutdown()
        self.httpd.server_close()

    def test_both_services(self) -> None:
        example = ExampleClient(self.base_url, headers=KEY)
        response = example.get_user_v2(GetUserRequest(user_id=3))
        self.assertEqual(response.user if response else None, USERS[3])
        with self.assertRaises(UserNotFound):
            example.get_user_v2(GetUserRequest(user_id=404))
        self.assertEqual(AdminClient(self.base_url, headers=KEY).auth(), ("jwt-for-admin", "admin"))


if __name__ == "__main__":
    unittest.main()
