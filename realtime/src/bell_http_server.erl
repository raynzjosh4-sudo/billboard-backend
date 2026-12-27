-module(bell_http_server).
-behaviour(gen_server).

-export([start_link/0]).
-export([init/1, handle_call/3, handle_cast/2, handle_info/2, terminate/2]).

-define(MAX_BODY_BYTES, 65536).

start_link() ->
    gen_server:start_link({local, ?MODULE}, ?MODULE, [], []).

init([]) ->
    Port = list_to_integer(os:getenv("PORT", "8081")),
    Opts = [binary, {packet, raw}, {active, false}, {reuseaddr, true}, {backlog, 128}],
    case gen_tcp:listen(Port, Opts) of
        {ok, ListenSock} ->
            Parent = self(),
            spawn_link(fun() -> accept_loop(ListenSock, Parent) end),
            {ok, #{listen_sock => ListenSock, port => Port}};
        {error, Reason} ->
            {stop, Reason}
    end.

handle_call(_Req, _From, State) -> {reply, ok, State}.
handle_cast(_Msg, State) -> {noreply, State}.
handle_info(_Info, State) -> {noreply, State}.

terminate(_Reason, State) ->
    case maps:get(listen_sock, State, undefined) of
        undefined -> ok;
        Sock -> gen_tcp:close(Sock)
    end.

accept_loop(ListenSock, Parent) ->
    case gen_tcp:accept(ListenSock) of
        {ok, Sock} ->
            spawn(fun() -> handle_connection(Sock) end),
            accept_loop(ListenSock, Parent);
        {error, closed} ->
            ok;
        {error, _} ->
            timer:sleep(25),
            accept_loop(ListenSock, Parent)
    end.

handle_connection(Sock) ->
    try
        case read_http_request(Sock) of
            {ok, Method, Path, Headers, Body} ->
                {Status, ContentType, RespBody} = bell_http_router:route(Method, Path, Headers, Body),
                send_http_response(Sock, Status, ContentType, RespBody);
            {error, too_large} ->
                send_http_response(Sock, 413, <<"application/json">>,
                    <<"{\"error\":{\"code\":\"payload_too_large\",\"message\":\"Request body too large\"}}">>);
            {error, _} ->
                send_http_response(Sock, 400, <<"application/json">>,
                    <<"{\"error\":{\"code\":\"bad_request\",\"message\":\"Malformed HTTP request\"}}">>)
        end
    catch
        _:_ ->
            _ = send_http_response(Sock, 500, <<"application/json">>,
                <<"{\"error\":{\"code\":\"internal_error\",\"message\":\"Internal server error\"}}">>)
    after
        gen_tcp:close(Sock)
    end.

read_http_request(Sock) ->
    read_headers(Sock, <<>>).

read_headers(Sock, Acc) ->
    case binary:split(Acc, <<"\r\n\r\n">>) of
        [HeaderBlock, Rest] ->
            Lines = binary:split(HeaderBlock, <<"\r\n">>, [global]),
            case Lines of
                [ReqLine | HeaderLines] ->
                    case binary:split(ReqLine, <<" ">>, [global]) of
                        [Method, Path | _] ->
                            Headers = parse_headers(HeaderLines),
                            ContentLen = parse_content_length(Headers),
                            case ContentLen > ?MAX_BODY_BYTES of
                                true -> {error, too_large};
                                false -> read_body(Sock, Method, Path, Headers, Rest, ContentLen)
                            end;
                        _ -> {error, bad_request}
                    end;
                _ -> {error, bad_request}
            end;
        [_] when byte_size(Acc) > 16384 ->
            {error, too_large};
        [_] ->
            case gen_tcp:recv(Sock, 0, 5000) of
                {ok, Chunk} -> read_headers(Sock, <<Acc/binary, Chunk/binary>>);
                {error, Reason} -> {error, Reason}
            end
    end.

read_body(_Sock, Method, Path, Headers, Rest, 0) ->
    {ok, Method, Path, Headers, case byte_size(Rest) of 0 -> <<>>; _ -> Rest end};
read_body(_Sock, Method, Path, Headers, Rest, Len) when byte_size(Rest) >= Len ->
    <<Body:Len/binary, _/binary>> = Rest,
    {ok, Method, Path, Headers, Body};
read_body(Sock, Method, Path, Headers, Rest, Len) ->
    Remaining = Len - byte_size(Rest),
    case gen_tcp:recv(Sock, Remaining, 5000) of
        {ok, More} -> {ok, Method, Path, Headers, <<Rest/binary, More/binary>>};
        {error, Reason} -> {error, Reason}
    end.

parse_headers(Lines) ->
    lists:foldl(
        fun(Line, Map) ->
            case binary:split(Line, <<":">>) of
                [K, V] ->
                    Key = string:lowercase(string:trim(K)),
                    Val = string:trim(V),
                    Map#{Key => Val};
                _ -> Map
            end
        end,
        #{},
        Lines
    ).

parse_content_length(Headers) ->
    case maps:get(<<"content-length">>, Headers, <<"0">>) of
        <<>> -> 0;
        Bin ->
            try binary_to_integer(Bin) of
                N when N >= 0 -> N;
                _ -> 0
            catch
                _:_ -> 0
            end
    end.

send_http_response(Sock, Status, ContentType, Body) ->
    Reason = status_reason(Status),
    Len = integer_to_binary(byte_size(Body)),
    Resp = [
        <<"HTTP/1.1 ">>, integer_to_binary(Status), <<" ">>, Reason, <<"\r\n">>,
        <<"Content-Type: ">>, ContentType, <<"\r\n">>,
        <<"Content-Length: ">>, Len, <<"\r\n">>,
        <<"Connection: close\r\n\r\n">>,
        Body
    ],
    gen_tcp:send(Sock, Resp).

status_reason(200) -> <<"OK">>;
status_reason(201) -> <<"Created">>;
status_reason(400) -> <<"Bad Request">>;
status_reason(401) -> <<"Unauthorized">>;
status_reason(403) -> <<"Forbidden">>;
status_reason(404) -> <<"Not Found">>;
status_reason(410) -> <<"Gone">>;
status_reason(413) -> <<"Payload Too Large">>;
status_reason(_) -> <<"Internal Server Error">>.
