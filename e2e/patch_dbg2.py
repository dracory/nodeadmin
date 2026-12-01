import io
src = io.open('zz_debug_test.go', encoding='utf8').read()
# replace the single promise-eval with two sync evals separated by a Go sleep
start = src.index('\tvar probe2 string')
end = src.index('\tt.Fail()')
bt = chr(96)
q = chr(34)
block = '\tvar connOut string\n'
block += '\tconnExpr := ' + bt + '(function(){' + bt + ' + "\n" + '
