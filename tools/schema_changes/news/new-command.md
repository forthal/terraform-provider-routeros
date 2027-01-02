Without `add` a resource takes over an item that the router makes, and a destroy leaves the item. Now RouterOS has `add` or `remove`.

1. Look at the resource first: does its create send `add` already (`DefaultCreate`)? Then an older release was the odd one, and there is nothing to do.
2. A yes of a person comes first. Without one, change nothing in how the resource creates and destroys.
3. Measure on a test router (recipe "measure"): what does `add` need, can it make a second item, and does `remove` also take away an item that the router made?
4. After the yes: the create takes over an item that is there, as before, and adds one only where none is. A destroy removes only what the provider
   added. Supported releases without the command keep the way of today.
5. Say in the description which release can do it.
