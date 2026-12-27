-module(bell_http_router).

-export([route/4]).

route(<<"GET">>, <<"/health">>, _Headers, _Body) ->
    Stats = bell_ets_store:stats(),
    json_response(200, Stats#{<<"status">> => <<"ok">>, <<"service">> => <<"billboard-realtime">>});

route(Method, RawPath, Headers, Body) ->
    Secret = list_to_binary(os:getenv("INTERNAL_SECRET", "dev-internal-secret")),
    Sig = maps:get(<<"x-billboard-signature">>, Headers, <<>>),
    case bell_hmac_auth:verify_hex(Secret, Body, Sig) of
        false ->
            error_response(401, <<"invalid_signature">>, <<"Invalid internal HMAC signature">>);
        true ->
            Parts = [P || P <- binary:split(strip_query(RawPath), <<"/">>, [global]), P =/= <<>>],
            dispatch_authed(Method, Parts, Headers, Body)
    end.

dispatch_authed(<<"POST">>, [<<"internal">>, <<"bells">>], _Headers, Body) ->
    case decode_json_map(Body) of
        {ok, Input} ->
            {ok, Bell} = bell_ets_store:create_bell(Input),
            json_response(201, #{<<"bell">> => Bell});
        error ->
            error_response(400, <<"invalid_json">>, <<"Invalid bell JSON payload">>)
    end;

dispatch_authed(<<"GET">>, [<<"internal">>, <<"users">>, UserId, <<"bells">>], _Headers, _Body) ->
    {ok, Bells} = bell_ets_store:list_user_bells(UserId),
    json_response(200, #{<<"bells">> => Bells});

dispatch_authed(<<"GET">>, [<<"internal">>, <<"users">>, UserId, <<"bells">>, <<"unread-count">>], _Headers, _Body) ->
    {ok, Count} = bell_ets_store:get_unread_count(UserId),
    json_response(200, #{<<"unread_count">> => Count});

dispatch_authed(<<"POST">>, [<<"internal">>, <<"bells">>, BellId, <<"accept">>], _Headers, Body) ->
    case decode_json_map(Body) of
        {ok, #{<<"actor_user_id">> := ActorId}} when is_binary(ActorId), ActorId =/= <<>> ->
            case bell_ets_store:accept_bell(BellId, ActorId) of
                {ok, Updated, Confirm} ->
                    json_response(200, #{<<"bell">> => Updated, <<"confirmation">> => Confirm});
                {error, not_found} ->
                    error_response(404, <<"not_found">>, <<"Bell not found">>);
                {error, expired} ->
                    error_response(410, <<"expired">>, <<"Bell has expired">>);
                {error, forbidden} ->
                    error_response(403, <<"forbidden">>, <<"Only the recipient can accept this bell">>)
            end;
        _ ->
            error_response(400, <<"invalid_request">>, <<"actor_user_id is required">>)
    end;

dispatch_authed(<<"POST">>, [<<"internal">>, <<"bells">>, BellId, <<"reply">>], _Headers, Body) ->
    case decode_json_map(Body) of
        {ok, Input} ->
            case bell_ets_store:reply_bell(BellId, Input) of
                {ok, Updated, Child} ->
                    json_response(201, #{<<"parent">> => Updated, <<"bell">> => Child});
                {error, not_found} ->
                    error_response(404, <<"not_found">>, <<"Bell not found">>);
                {error, expired} ->
                    error_response(410, <<"expired">>, <<"Bell has expired">>)
            end;
        error ->
            error_response(400, <<"invalid_json">>, <<"Invalid reply JSON payload">>)
    end;

dispatch_authed(<<"DELETE">>, [<<"internal">>, <<"statuses">>, StatusId, <<"bells">>], _Headers, _Body) ->
    {ok, RemovedCount} = bell_ets_store:expire_status_bells(StatusId),
    json_response(200, #{<<"removed">> => RemovedCount});

dispatch_authed(_Method, _Parts, _Headers, _Body) ->
    error_response(404, <<"not_found">>, <<"Route not found">>).

decode_json_map(<<>>) ->
    {ok, #{}};
decode_json_map(Body) ->
    try json:decode(Body) of
        Map when is_map(Map) -> {ok, Map};
        _ -> error
    catch
        _:_ -> error
    end.

strip_query(RawPath) ->
    case binary:split(RawPath, <<"?">>) of
        [Path | _] -> Path;
        [] -> RawPath
    end.

json_response(Status, Term) ->
    Json = iolist_to_binary(json:encode(Term)),
    {Status, <<"application/json">>, Json}.

error_response(Status, Code, Msg) ->
    json_response(Status, #{<<"error">> => #{<<"code">> => Code, <<"message">> => Msg}}).
