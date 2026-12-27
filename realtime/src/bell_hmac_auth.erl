-module(bell_hmac_auth).

-export([compute_hex/2, verify_hex/3]).

-spec compute_hex(binary(), binary()) -> binary().
compute_hex(Secret, Payload) when is_binary(Secret), is_binary(Payload) ->
    Mac = crypto:mac(hmac, sha256, Secret, Payload),
    binary:encode_hex(Mac, lowercase).

-spec verify_hex(binary(), binary(), binary()) -> boolean().
verify_hex(<<>>, _Payload, _ProvidedHex) ->
    false;
verify_hex(_Secret, _Payload, <<>>) ->
    false;
verify_hex(Secret, Payload, ProvidedHex) when is_binary(Secret), is_binary(Payload), is_binary(ProvidedHex) ->
    ExpectedHex = compute_hex(Secret, Payload),
    LowerProvided = string:lowercase(string:trim(ProvidedHex)),
    case byte_size(LowerProvided) =:= byte_size(ExpectedHex) of
        true -> crypto:hash_equals(ExpectedHex, LowerProvided);
        false -> false
    end.
