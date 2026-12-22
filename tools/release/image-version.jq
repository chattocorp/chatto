# Only SemVer tags that Docker can represent. Build metadata contains "+".
def valid_version($channel):
  type == "string" and
  test("^(0|[1-9][0-9]*)[.](0|[1-9][0-9]*)[.](0|[1-9][0-9]*)(-[0-9A-Za-z-]+([.][0-9A-Za-z-]+)*)?$") and
  (if contains("-") then
    $channel == "next" and (sub("^[^-]+-"; "") | split(".") | all(test("^0[0-9]+$") | not))
  else true end);

# Compare numeric identifiers by digit count then text, without rounding.
# SemVer orders numeric identifiers before text, and finals after prereleases.
def precedence:
  def identifier: if test("^[0-9]+$") then [0, length, .] else [1, .] end;
  [split("-")[0] | split(".")[] | identifier] +
  (if contains("-") then [0, (sub("^[^-]+-"; "") | split(".") | map(identifier))]
   else [1] end);
