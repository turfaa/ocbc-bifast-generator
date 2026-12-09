`golden.txt` is the output of a reference generator for the synthetic input in
`bifast_test.go`, with position 1289 (DoubleCheck_CustRefNo) changed from `0`
to `1`. With that position set back to `0`, its SHA-256 is
`e3c0b81abe4eb45e1e048b28256445012c6242020e10478552c8fff0b9c66f68`, which the
test checks. Every value in it (org ID, accounts, names, e-mail) is made up.
