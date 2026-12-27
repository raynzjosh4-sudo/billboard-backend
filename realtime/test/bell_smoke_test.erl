-module(bell_smoke_test).

-export([run/0]).

run() ->
    {ok, _} = application:ensure_all_started(billboard_realtime),
    {200, _, Health} = bell_http_router:route(<<"GET">>, <<"/health">>, #{}, <<>>),
    io:format("HEALTH=~s~n", [Health]),

    %% Unauthenticated internal call must return 401.
    {401, _, _} = bell_http_router:route(<<"GET">>, <<"/internal/users/u1/bells">>, #{}, <<>>),

    Secret = list_to_binary(os:getenv("INTERNAL_SECRET", "test-secret-123")),
    EmptySig = bell_hmac_auth:compute_hex(Secret, <<>>),

    %% Create a status-linked Bell from Alice -> Bob.
    CreateBody = iolist_to_binary(json:encode(#{
        <<"sender_id">> => <<"alice">>,
        <<"recipient_id">> => <<"bob">>,
        <<"sender_name">> => <<"Alice">>,
        <<"sender_handle">> => <<"@alice">>,
        <<"recipient_name">> => <<"Bob">>,
        <<"recipient_handle">> => <<"@bob">>,
        <<"kind">> => <<"request">>,
        <<"target_id">> => <<"WHATSAPP">>,
        <<"payload_value">> => <<"+256700000000">>,
        <<"note">> => <<"Let us connect on WhatsApp">>,
        <<"linked_status_id">> => <<"st-99">>
    })),
    CreateSig = bell_hmac_auth:compute_hex(Secret, CreateBody),
    {201, _, CreatedRaw} = bell_http_router:route(
        <<"POST">>, <<"/internal/bells">>,
        #{<<"x-billboard-signature">> => CreateSig}, CreateBody
    ),
    #{<<"bell">> := #{<<"id">> := BellId}} = json:decode(CreatedRaw),

    %% Bob should have unread_count = 1.
    {200, _, UnreadRaw} = bell_http_router:route(
        <<"GET">>, <<"/internal/users/bob/bells/unread-count">>,
        #{<<"x-billboard-signature">> => EmptySig}, <<>>
    ),
    #{<<"unread_count">> := 1} = json:decode(UnreadRaw),

    %% Alice cannot accept Bob's bell (403).
    BadAcceptBody = iolist_to_binary(json:encode(#{<<"actor_user_id">> => <<"alice">>})),
    BadAcceptSig = bell_hmac_auth:compute_hex(Secret, BadAcceptBody),
    {403, _, _} = bell_http_router:route(
        <<"POST">>, <<"/internal/bells/", BellId/binary, "/accept">>,
        #{<<"x-billboard-signature">> => BadAcceptSig}, BadAcceptBody
    ),

    %% Bob accepts the bell (creates confirmation bell linked to st-99).
    AcceptBody = iolist_to_binary(json:encode(#{<<"actor_user_id">> => <<"bob">>})),
    AcceptSig = bell_hmac_auth:compute_hex(Secret, AcceptBody),
    {200, _, _} = bell_http_router:route(
        <<"POST">>, <<"/internal/bells/", BellId/binary, "/accept">>,
        #{<<"x-billboard-signature">> => AcceptSig}, AcceptBody
    ),

    %% Unread count drops to 0 after accept.
    {200, _, UnreadAfterRaw} = bell_http_router:route(
        <<"GET">>, <<"/internal/users/bob/bells/unread-count">>,
        #{<<"x-billboard-signature">> => EmptySig}, <<>>
    ),
    #{<<"unread_count">> := 0} = json:decode(UnreadAfterRaw),

    %% Deleting linked status cascades and removes both original + confirmation bells (2).
    {200, _, DelRaw} = bell_http_router:route(
        <<"DELETE">>, <<"/internal/statuses/st-99/bells">>,
        #{<<"x-billboard-signature">> => EmptySig}, <<>>
    ),
    #{<<"removed">> := 2} = json:decode(DelRaw),

    %% Bob's list is now empty.
    {200, _, AfterRaw} = bell_http_router:route(
        <<"GET">>, <<"/internal/users/bob/bells">>,
        #{<<"x-billboard-signature">> => EmptySig}, <<>>
    ),
    #{<<"bells">> := []} = json:decode(AfterRaw),

    %% Already-expired bell is immediately pruned.
    PastExp = bell_ets_store:now_ms() - 5000,
    ExpiredBody = iolist_to_binary(json:encode(#{
        <<"sender_id">> => <<"alice">>,
        <<"recipient_id">> => <<"bob">>,
        <<"kind">> => <<"ping">>,
        <<"payload_value">> => <<"old ping">>,
        <<"linked_status_expires_at_ms">> => PastExp
    })),
    ExpiredSig = bell_hmac_auth:compute_hex(Secret, ExpiredBody),
    {201, _, _} = bell_http_router:route(
        <<"POST">>, <<"/internal/bells">>,
        #{<<"x-billboard-signature">> => ExpiredSig}, ExpiredBody
    ),
    {ok, 1} = bell_ets_store:sweep_expired(),

    io:format("ERLANG_BELLS_SMOKE_OK~n"),
    halt(0).
