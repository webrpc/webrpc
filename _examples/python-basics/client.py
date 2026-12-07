"""Calls a running server.py with the generated clients:
python3 client.py [base_url]."""

import sys

from example_gen import AdminClient, ExampleClient, GetUserRequest, UserNotFound
from service import ACCESS_KEY


def main(base_url: str) -> None:
    # The default transport is urllib.request from the standard library. Pass
    # another Transport to reuse connections: see the README.
    example = ExampleClient(base_url, headers={"X-Access-Key": ACCESS_KEY})
    print("status:", example.status())
    print("version:", example.version())
    response = example.get_user_v2(GetUserRequest(user_id=1))
    print("user:", response.user if response else None)
    print("users with an 'o':", [user.username for user in example.find_users("o")])
    print("first user with an 'a':", [user.username for user in example.find_users("a", limit=1)])
    print("intents of bob:", example.count_intents(2))
    try:
        example.get_user_v2(GetUserRequest(user_id=404))
    except UserNotFound as err:
        print("error:", err.status, err.name, err.cause)

    jwt, role = AdminClient(base_url, headers={"X-Access-Key": ACCESS_KEY}).auth()
    print("admin auth:", jwt, role)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:4242")
